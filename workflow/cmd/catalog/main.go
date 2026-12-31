// Command catalog serves the independently authenticated media-workflow MCP endpoint.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net"
	"os"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	configpb "media_agent/internal/hertz_gen/config"
	"media_agent/internal/hertz_infra/mcpprotocol"
	"media_agent/workflow/biz/dal"
	definitionrepo "media_agent/workflow/biz/dal/repo/definition"
	draftrepo "media_agent/workflow/biz/dal/repo/draft"
	"media_agent/workflow/biz/dal/repo/receipts"
	runtimerepo "media_agent/workflow/biz/dal/repo/runtime"
	"media_agent/workflow/biz/handler/assembly"
	"media_agent/workflow/biz/handler/catalogmcp"
	"media_agent/workflow/biz/handler/definition"
	"media_agent/workflow/biz/handler/draft"
	"media_agent/workflow/biz/handler/runtime"
	"media_agent/workflow/biz/workflow/catalogrun"
	engine "media_agent/workflow/biz/workflow/runtime"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:18093", "loopback host and port for local integration")
	web := flag.String("web", "", "serve the independently built catalog UI from this directory")
	migrate := flag.Bool("migrate", false, "apply this service's migrations to its dedicated database before serving")
	dir := flag.String("migrations", "migrations/catalog", "migration directory")
	flag.Parse()
	if err := run(*addr, *dir, *web, *migrate); err != nil {
		log.Fatal(err)
	}
}

func run(addr, dir, web string, migrate bool) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return errors.New("catalog requires a loopback listener")
	}
	access, err := catalogmcp.LoadAccess(catalogmcp.AccessConfig{
		CredentialsFile: os.Getenv("CATALOG_AUTH_FILE"),
		OAuthOrigin:     os.Getenv("CATALOG_OAUTH_ORIGIN"),
		OAuthCallback:   os.Getenv("CATALOG_OAUTH_CALLBACK"),
		InfraIssuer:     os.Getenv("CATALOG_INFRA_ISSUER"),
		InfraJWKSURL:    os.Getenv("CATALOG_INFRA_JWKS_URL"),
	})
	if err != nil {
		return err
	}
	dsn := os.Getenv("CATALOG_DSN")
	if dsn == "" {
		return errors.New("CATALOG_DSN is required")
	}
	if migrate {
		if err := dal.Migrate(dir, &configpb.DatabaseConfig{Dsn: dsn, MigrateOnStart: true}); err != nil {
			return errors.New("catalog migration failed, verify database and migration directory")
		}
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return errors.New("cannot connect to catalog database")
	}
	pool, err := db.DB()
	if err != nil {
		return errors.New("cannot open catalog pool")
	}
	defer pool.Close()
	pool.SetMaxOpenConns(12)
	pool.SetConnMaxLifetime(30 * time.Minute)
	if err := db.Exec("SELECT video_definition_id,interactive_image,automatic_image FROM catalog_video_parts,catalog_receipts,catalog_definitions,catalog_workflows,catalog_field_refs,catalog_releases,catalog_recipes,catalog_capabilities,catalog_jobs,catalog_resources LIMIT 0").Error; err != nil {
		return errors.New("catalog schema is unavailable, check dedicated database and -migrate")
	}
	executor := catalogrun.Runner{Tx: dal.NewTxRunner(db), Receipts: receipts.New(db)}
	tools := append(definition.Tools(definitionrepo.New(db)), draft.Tools(draftrepo.New(db))...)
	tools = append(tools, draft.ReleaseTools(draftrepo.New(db))...)
	tools = append(tools, runtime.Tools(runtimerepo.New(db), draftrepo.New(db))...)
	tools = append(tools, assembly.Tool(runtimerepo.New(db)))
	endpoint, err := catalogmcp.New("media-workflow", access, executor, tools)
	if err != nil {
		return err
	}
	h := server.Default(server.WithHostPorts(addr), server.WithMaxRequestBodySize(2<<20), server.WithReadTimeout(10*time.Second), server.WithWriteTimeout(30*time.Second))
	access.OAuth.Register(h)
	h.GET("/health", func(ctx context.Context, c *app.RequestContext) {
		ctx, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		if pool.PingContext(ctx) != nil {
			c.Status(503)
			return
		}
		c.Status(200)
	})
	h.POST("/mcp", func(ctx context.Context, c *app.RequestContext) {
		ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
		defer cancel()
		mcpprotocol.ServeHertz(ctx, c, endpoint)
	})
	if err := catalogmcp.RegisterWeb(h, web, access, executor, tools); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	engine.Start(ctx, dal.NewTxRunner(db), runtimerepo.New(db))
	h.Spin()
	return nil
}
