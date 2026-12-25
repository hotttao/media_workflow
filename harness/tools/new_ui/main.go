// new_ui renders internal/templates/ui. Run with make new-ui ui_demo.
package main

import (
	"fmt"
	"log"
	"os"
	"strings"

	"media_infra/harness/tools/internal/scaffold"
)

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: new_ui <name>")
	}
	root, err := scaffold.Root()
	if err != nil {
		log.Fatal(err)
	}
	if err := createUI(root, os.Args[1]); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("cd %s && npm ci && npm run dev\n", os.Args[1])
}

func createUI(root, name string) error {
	if err := scaffold.ValidateName(name); err != nil {
		return err
	}
	data := struct{ Name, App string }{name, strings.ReplaceAll(name, "_", "-")}
	return scaffold.Create(root, "ui", data, []scaffold.Output{{Source: ".", Target: name}}, nil)
}
