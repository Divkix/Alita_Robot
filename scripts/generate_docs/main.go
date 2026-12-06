// Package main writes the command sections of the documentation site from the
// bot itself, so they cannot drift from the code. It loads every module the way
// the bot does and reads the command manifest WrapCommand records: each
// command's module, aliases, checks and the admin rights they need. It adds the
// one-line descriptions of en.yml <module>_extend_msg (the /commands menu text,
// falling back to the command's line in <module>_help_msg), the sample calls of
// config.yml <cmd>_example and the /help names of config.yml alt_names.
//
// A page owns everything outside its generated blocks. A module's block is
//
//	<!-- generated:commands Bans (make generate-docs writes this block) -->
//	<!-- /generated:commands -->
//
// in a Markdown (.md) page, and the full reference names "all" instead of a
// module. Every module with a command needs exactly one block.
// api-reference/lock-types.md is generated whole from alita/modules/locks.go.
//
// make generate-docs rewrites the blocks in place; make check-docs runs -check,
// which fails when a committed page differs from what would be written. Both
// clear DATABASE_URL: loading the modules runs alita/db's init, which would
// connect to it.
package main

import (
	"flag"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/PaulSonOfLars/gotgbot/v2/ext"
	log "github.com/sirupsen/logrus"

	"github.com/divkix/Alita_Robot/alita/modules"
	"github.com/divkix/Alita_Robot/alita/utils/helpers"
)

// docsDir is the docs content root, relative to the repository root.
const docsDir = "docs/src/content/docs"

func main() {
	check := flag.Bool("check", false, "fail when a page differs from what would be generated, instead of writing it")
	flag.Parse()
	// Module loaders log every registration; only problems matter here.
	log.SetLevel(log.WarnLevel)

	root, err := findProjectRoot()
	if err != nil {
		log.Fatalf("find project root: %v", err)
	}
	files, err := generate(root)
	if err != nil {
		log.Fatal(err)
	}
	docsRoot := filepath.Join(root, docsDir)
	paths := slices.Sorted(maps.Keys(files))

	var stale []string
	for _, path := range paths {
		current, err := os.ReadFile(filepath.Join(docsRoot, path))
		if err != nil && !os.IsNotExist(err) {
			log.Fatalf("read %s: %v", path, err)
		}
		if string(current) == files[path] {
			continue
		}
		stale = append(stale, path)
		if *check {
			continue
		}
		if err := os.WriteFile(filepath.Join(docsRoot, path), []byte(files[path]), 0o600); err != nil {
			log.Fatalf("write %s: %v", path, err)
		}
	}

	switch {
	case *check && len(stale) > 0:
		fmt.Printf("❌ %d of %d generated page(s) are out of date; run make generate-docs:\n  %s\n",
			len(stale), len(paths), strings.Join(stale, "\n  "))
		os.Exit(1)
	case *check:
		fmt.Printf("✅ %d generated page(s) match the code\n", len(paths))
	default:
		fmt.Printf("✅ Updated %d of %d generated page(s) in %s\n", len(stale), len(paths), docsDir)
	}
}

// generate returns every generated page's full content, keyed by its path
// under docsDir.
func generate(root string) (map[string]string, error) {
	modules.LoadAllModules(ext.NewDispatcher(&ext.DispatcherOpts{MaxRoutines: -1}))
	text, err := readLocales(filepath.Join(root, "locales"))
	if err != nil {
		return nil, err
	}
	pages, err := readPages(filepath.Join(root, docsDir))
	if err != nil {
		return nil, err
	}
	files, err := renderPages(pages, buildModules(helpers.CommandManifest(), text))
	if err != nil {
		return nil, err
	}
	locks, err := parseLockTypes(filepath.Join(root, "alita", "modules", "locks.go"))
	if err != nil {
		return nil, err
	}
	files["api-reference/lock-types.md"] = renderLockTypes(locks)
	return files, nil
}

// findProjectRoot finds the repository root by looking for go.mod.
func findProjectRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("could not find project root (go.mod)")
		}
		dir = parent
	}
}
