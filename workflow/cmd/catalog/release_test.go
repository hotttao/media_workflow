package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"media_agent/workflow/biz/dal"
	definitionrepo "media_agent/workflow/biz/dal/repo/definition"
	draftrepo "media_agent/workflow/biz/dal/repo/draft"
	"media_agent/workflow/biz/dal/repo/receipts"
	"media_agent/workflow/biz/handler/definition"
	"media_agent/workflow/biz/handler/draft"
	"media_agent/workflow/biz/shared/catalog"
	"media_agent/workflow/biz/workflow/catalogrun"
)

// TestPublicationLifecycle exercises actual owner locks, receipts, PostgreSQL
// graph extraction and atomic rollback using a private schema.
func TestPublicationLifecycle(t *testing.T) {
	dsn := os.Getenv("GRAPH_TEST_DSN")
	if dsn == "" {
		t.Skip("set GRAPH_TEST_DSN to run against PostgreSQL")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	defer pool.Close()
	pool.SetMaxOpenConns(1)
	schema := "graph_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, db.Exec("CREATE SCHEMA "+schema).Error)
	defer func() { require.NoError(t, db.Exec("DROP SCHEMA "+schema+" CASCADE").Error) }()
	require.NoError(t, db.Exec("SET search_path TO "+schema).Error)
	paths, err := filepath.Glob("../../migrations/catalog/*.up.sql")
	require.NoError(t, err)
	require.NotEmpty(t, paths)
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		require.NoError(t, db.Exec(string(raw)).Error)
	}
	runner := catalogrun.Runner{Tx: dal.NewTxRunner(db), Receipts: receipts.New(db)}
	repository := draftrepo.New(db)
	tools := map[string]catalog.Tool{}
	for _, group := range [][]catalog.Tool{definition.Tools(definitionrepo.New(db)), draft.Tools(repository), draft.ReleaseTools(repository)} {
		for _, tool := range group {
			tools[tool.Name] = tool
		}
	}
	type obj = map[string]any
	owner := "alice"
	call := func(name, key string, input obj, failure string) obj {
		t.Helper()
		raw, err := json.Marshal(input)
		require.NoError(t, err)
		tool, ok := tools[name]
		require.True(t, ok)
		result, err := runner.Run(t.Context(), tool, owner, key, raw)
		if failure != "" {
			var f *catalog.Failure
			if failure == "db_error" {
				require.Error(t, err)
				require.False(t, errors.As(err, &f))
			} else {
				require.ErrorAs(t, err, &f)
				require.Equal(t, failure, f.Code)
			}
			return nil
		}
		require.NoError(t, err)
		var out obj
		require.NoError(t, json.Unmarshal(result, &out))
		return out
	}
	create := func(name string) obj {
		return call("create_definition", name, obj{"key": name, "root_message": name, "fields": []obj{
			{"name": "title", "number": 1, "type": "string", "repeated": false},
			{"name": "other", "number": 2, "type": "string", "repeated": false},
		}}, "")
	}
	t.Run("new draft receipts are owner scoped", func(t *testing.T) {
		defer func() { owner = "alice" }()
		owner = "producer"
		const create = "create_workflow_draft"
		graph := obj{"name": "storyboard", "nodes": []obj{{"key": "intro", "inputs": []obj{}}}}
		saved := call(create, "intent", graph, "")
		require.Equal(t, saved, call(create, "intent", graph, ""))
		require.Equal(t, obj{"kind": "workflow.draft", "id": saved["workflow_id"], "revision": float64(1)}, saved["ref"])
		call(create, "intent", obj{"name": "other", "nodes": []obj{}}, "request_conflict")
		require.Len(t, call("list_workflow_drafts", "", obj{}, "")["items"], 1)
		owner = "other"
		call("get_workflow_draft", "", obj{"workflow_id": saved["workflow_id"]}, "not_found")
		require.NotEqual(t, saved["workflow_id"], call(create, "intent", graph, "")["workflow_id"])
	})
	t.Run("private signatures and reusable graphs", func(t *testing.T) {
		image, meta := create("CatalogImage"), create("CatalogSignal")
		def := image["definition_id"]
		sig := obj{"key": "comfy.image", "binding": "pull:comfy", "definition_id": def, "ports": []string{"image"}}
		owner = "bob"
		call("publish_workflow_capability", "hidden", sig, "not_found")
		owner = "alice"
		sig["ports"] = []string{"image", "image"}
		call("publish_workflow_capability", "bad", sig, "invalid_input")
		sig["ports"] = []string{"image"}
		call("publish_workflow_capability", "signature", sig, "")
		call("publish_workflow_capability", "again", sig, "already_registered")
		require.Len(t, call("list_workflow_capabilities", "", obj{"query": "COMFY", "definition_id": def}, "")["items"], 1)
		require.Len(t, call("list_workflow_capabilities", "", obj{"query": "comfy", "definition_id": meta["definition_id"]}, "")["items"], 0)
		first := call("list_workflow_capabilities", "", obj{"limit": 5}, "")
		require.Len(t, first["items"], 5)
		require.Len(t, call("list_workflow_capabilities", "", obj{"after": first["next_after"]}, "")["items"], 1)
		target := obj{"definition_id": meta["definition_id"], "path": []int{1}}
		node := obj{"key": "custom", "capability": "comfy.image", "binding": "pull:wrong", "definition_id": def,
			"inputs": []obj{{"port": "title", "usage": "recipe", "definition_id": meta["definition_id"], "path": []int{1}}}}
		graph := obj{"name": "external", "nodes": []obj{node}}
		saved := call("save_workflow_draft", "device", graph, "")
		publish := obj{"workflow_id": saved["workflow_id"], "expected_revision": 1}
		call("publish_workflow", "mismatch", publish, "capability_unavailable")
		graph["workflow_id"], graph["expected_revision"], node["binding"] = saved["workflow_id"], 1, sig["binding"]
		call("save_workflow_draft", "device-fix", graph, "")
		publish["expected_revision"] = 2
		version := call("publish_workflow", "bound", publish, "")["version_id"]
		register := obj{"name": "Frame", "version_id": version}
		recipe := call("register_workflow_recipe", "register", register, "")
		require.Equal(t, recipe, call("register_workflow_recipe", "register", register, ""))
		require.Len(t, call("list_workflow_recipes", "", obj{"query": "FRAME", "definition_id": def}, "")["items"], 1)
		retireCap := obj{"key": sig["key"], "confirm": true}
		call("retire_workflow_capability", "stop-cap", retireCap, "workflow_in_use")
		copyInput := obj{"recipe_id": recipe["recipe_id"], "name": "editable"}
		owner = "bob"
		require.Empty(t, call("list_workflow_recipes", "", obj{}, "")["items"])
		call("create_draft_from_recipe", "cross", copyInput, "not_found")
		owner = "alice"
		copied := call("create_draft_from_recipe", "copy", copyInput, "")
		require.Equal(t, copied, call("create_draft_from_recipe", "copy", copyInput, ""))
		require.NotEqual(t, saved["workflow_id"], copied["workflow_id"])
		require.Equal(t, "editable", copied["name"])
		report := call("inspect_field_removal", "", target, "")
		require.Len(t, report["impacts"], 2)
		call("retire_workflow_recipe", "withdraw", obj{"recipe_id": recipe["recipe_id"], "confirm": true}, "")
		call("create_draft_from_recipe", "blocked", copyInput, "recipe_retired")
		replacement := call("register_workflow_recipe", "replacement", register, "")
		copyInput["recipe_id"] = replacement["recipe_id"]
		call("retire_workflow", "stop-version", obj{"version_id": version, "confirm": true}, "")
		call("create_draft_from_recipe", "blocked2", copyInput, "recipe_retired")
		call("register_workflow_recipe", "inactive", register, "recipe_retired")
		require.Empty(t, call("list_workflow_recipes", "", obj{}, "")["items"])
		require.Len(t, call("list_workflow_recipes", "", obj{"include_retired": true}, "")["items"], 2)
		call("retire_workflow_capability", "stop-cap", retireCap, "")
		call("publish_workflow", "stale-cap", obj{"workflow_id": copied["workflow_id"], "expected_revision": 1}, "capability_unavailable")
		call("delete_workflow_draft", "original", obj{"workflow_id": saved["workflow_id"], "expected_revision": 2, "confirm": true}, "")
		impacts := call("inspect_field_removal", "", target, "")["impacts"].([]any)
		require.Len(t, impacts, 1)
		require.Equal(t, copied["workflow_id"], impacts[0].(obj)["workflow_id"])
		target["expected_digest"] = meta["digest"]
		call("remove_definition_field", "blocked-field", target, "field_in_use")
		node["inputs"] = []obj{}
		node["capability"] = "builtin.copy"
		node["binding"] = "local"
		graph["workflow_id"] = copied["workflow_id"]
		call("save_workflow_draft", "copied-edit", graph, "")
		call("remove_definition_field", "field", target, "")
	})
	image, meta := create("Image"), create("Meta")
	input := obj{"port": "prompt", "definition_id": meta["definition_id"], "usage": "template", "path": []int{1}}
	source := obj{"key": "start", "inputs": []obj{input}, "definition_id": image["definition_id"], "capability": "builtin.copy"}
	link := obj{"port": "image", "source": "start", "output": "image"}
	finish := obj{"key": "finish", "inputs": []obj{}, "links": []obj{link}, "definition_id": image["definition_id"], "capability": "builtin.rotate", "binding": "local", "params": obj{"angle": 180}}
	graph := obj{"name": "example", "nodes": []obj{finish, source}}
	link["output"] = "missing"
	call("save_workflow_draft", "save", graph, "invalid_input")
	link["output"] = "image"
	source["links"] = []obj{{"source": "finish", "port": "image", "output": "image"}}
	call("save_workflow_draft", "save", graph, "invalid_input")
	delete(source, "links")
	saved := call("save_workflow_draft", "save", graph, "")
	id := saved["workflow_id"]
	publish := obj{"workflow_id": id, "expected_revision": 1}
	call("publish_workflow", "publish", publish, "unbound_node")
	graph["workflow_id"], graph["expected_revision"], source["binding"] = id, 1, "local"
	call("save_workflow_draft", "edit", graph, "")
	call("publish_workflow", "publish", publish, "revision_conflict")
	publish["expected_revision"] = 2
	release := call("publish_workflow", "publish", publish, "")
	require.Equal(t, release, call("publish_workflow", "publish", publish, ""))
	require.Equal(t, release, call("publish_workflow", "republish", publish, ""))
	version := obj{"version_id": release["version_id"]}
	owner = "bob"
	call("get_workflow_release", "", version, "not_found")
	owner = "alice"
	get := func() obj { return call("get_workflow_release", "", version, "") }
	snapshot := get()["plan"].(obj)
	require.Equal(t, "start", snapshot["nodes"].([]any)[0].(obj)["key"])
	require.Len(t, snapshot["definitions"], 2)
	graph["expected_revision"] = 2
	source["inputs"] = []obj{}
	call("save_workflow_draft", "edit2", graph, "")
	require.Equal(t, snapshot, get()["plan"])
	call("delete_workflow_draft", "delete", obj{"workflow_id": id, "expected_revision": 3, "confirm": true}, "workflow_in_use")
	target := obj{"definition_id": meta["definition_id"], "path": []int{1}}
	inspect := func() obj { return call("inspect_field_removal", "", target, "") }
	report := inspect()
	hit := report["impacts"].([]any)[0].(obj)
	require.Equal(t, "executable", hit["locations"].([]any)[0].(obj)["kind"])
	remove := obj{"definition_id": meta["definition_id"], "path": []int{1}, "expected_digest": meta["digest"]}
	call("remove_definition_field", "remove", remove, "field_in_use")
	remove["confirmation"], remove["confirm"] = report["confirmation"], true
	retire := obj{"version_id": version["version_id"], "confirm": false}
	call("retire_workflow", "retire", retire, "invalid_input")
	retire["confirm"] = true
	call("retire_workflow", "retire", retire, "")
	require.Equal(t, true, inspect()["can_delete"])
	require.Equal(t, "retired", get()["status"])
	call("cascade_remove_definition_field", "cascade", remove, "confirmation_changed")
	source["inputs"] = []obj{input}
	graph["expected_revision"] = 3
	call("save_workflow_draft", "edit3", graph, "")
	remove["confirmation"] = inspect()["confirmation"]
	publish["expected_revision"] = 4
	second := call("publish_workflow", "new", publish, "")
	call("cascade_remove_definition_field", "cascade", remove, "confirmation_changed")
	delete(graph, "workflow_id")
	delete(graph, "expected_revision")
	call("save_workflow_draft", "another", graph, "")
	before := inspect()
	require.Len(t, before["impacts"], 2)
	remove["confirmation"] = before["confirmation"]
	require.NoError(t, db.Exec("ALTER TABLE catalog_definitions ADD CONSTRAINT reject_edit CHECK (key <> 'Meta') NOT VALID").Error)
	call("cascade_remove_definition_field", "cascade", remove, "db_error")
	require.Equal(t, before, inspect())
	require.NoError(t, db.Exec("ALTER TABLE catalog_definitions DROP CONSTRAINT reject_edit").Error)
	deleted := call("cascade_remove_definition_field", "cascade", remove, "")
	require.Len(t, deleted["deleted_workflow_ids"], 2)
	require.Equal(t, []any{second["version_id"]}, deleted["retired_version_ids"])
	require.Equal(t, deleted, call("cascade_remove_definition_field", "cascade", remove, ""))
	call("get_workflow_draft", "", obj{"workflow_id": id}, "not_found")
	require.Equal(t, snapshot, get()["plan"])
	require.Len(t, call("list_workflow_releases", "", obj{"workflow_id": id}, "")["items"], 2)
}
