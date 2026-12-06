package main

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	blockEnd  = "<!-- /generated:commands -->"
	allBlocks = "all"
)

// blockRe matches one generated block; group 1 is its opening marker, group 2
// the module it names.
var blockRe = regexp.MustCompile(`(?s)(<!-- generated:commands (\w+)[^>]*-->)\n.*?` + regexp.QuoteMeta(blockEnd))

// readPages returns the Markdown pages under docsRoot that hold a generated
// block, keyed by their path under docsRoot. MDX pages cannot hold one: MDX
// rejects HTML comments.
func readPages(docsRoot string) (map[string]string, error) {
	pages := map[string]string{}
	err := filepath.WalkDir(docsRoot, func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(file) != ".md" {
			return err
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		if strings.Contains(string(raw), "<!-- generated:commands") {
			rel, err := filepath.Rel(docsRoot, file)
			if err != nil {
				return err
			}
			pages[filepath.ToSlash(rel)] = string(raw)
		}
		return nil
	})
	return pages, err
}

// pageURL is the site URL of a page path: commands/bans/index.md → /commands/bans/.
func pageURL(page string) string {
	return "/" + strings.TrimSuffix(strings.TrimSuffix(page, ".md"), "index")
}

// renderPages rewrites every page's generated blocks. Each module with a
// command must have exactly one block, and a block must name a module or "all".
func renderPages(pages map[string]string, mods []module) (map[string]string, error) {
	byName := map[string]module{}
	for _, m := range mods {
		byName[m.Name] = m
	}
	home := map[string]string{}
	var errs []error
	for _, page := range slices.Sorted(maps.Keys(pages)) {
		content := pages[page]
		if opened, matched := strings.Count(content, "<!-- generated:commands "), len(blockRe.FindAllString(content, -1)); opened != matched {
			errs = append(errs, fmt.Errorf("%s: a generated:commands block is not closed by %s", page, blockEnd))
		}
		for _, m := range blockRe.FindAllStringSubmatch(content, -1) {
			name := m[2]
			if _, ok := byName[name]; !ok && name != allBlocks {
				errs = append(errs, fmt.Errorf("%s: generated:commands names %q, which registers no command", page, name))
			} else if other, dup := home[name]; dup {
				errs = append(errs, fmt.Errorf("%s and %s both hold the generated:commands %s block", other, page, name))
			}
			home[name] = page
		}
	}
	for _, m := range mods {
		if _, ok := home[m.Name]; !ok {
			errs = append(errs, fmt.Errorf("no page holds <!-- generated:commands %s --> for its %d command(s)", m.Name, len(m.Commands)))
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}

	urls := map[string]string{}
	for name, page := range home {
		urls[name] = pageURL(path.Clean(page))
	}
	out := map[string]string{}
	for page, content := range pages {
		out[page] = blockRe.ReplaceAllStringFunc(content, func(block string) string {
			m := blockRe.FindStringSubmatch(block)
			body := renderReference(mods, urls)
			if m[2] != allBlocks {
				body = renderModule(byName[m[2]])
			}
			return m[1] + "\n\n" + body + "\n" + blockEnd
		})
	}
	return out, nil
}
