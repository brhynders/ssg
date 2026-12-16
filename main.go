// ssg turns the site/ folder into a website in .website. Every file in it ends
// up at the same path.
//
//	.md     becomes HTML, inside the layout it names
//	.html   is a page, and can name a layout too
//	others  are copied as they are
//
// Both kinds of page can use {{ }} and {% %}.
//
// Usage:
//
//	ssg               build the site
//	ssg serve [addr]  build, serve on addr (default localhost:8080), and
//	                  rebuild and reload the browser on changes
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/flosch/pongo2/v6"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"
	"go.yaml.in/yaml/v3"
)

const (
	siteDir    = "site"
	layoutsDir = "layouts"
	outDir     = ".website"
)

var markdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithRendererOptions(html.WithUnsafe()), // allow raw HTML in .md files
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "ssg:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	switch {
	case len(args) == 0:
		return build()
	case args[0] == "serve" && len(args) == 1:
		return serve("localhost:8080")
	case args[0] == "serve" && len(args) == 2:
		return serve(args[1])
	}
	return errors.New("usage: ssg [serve [addr]]")
}

// page is one .md or .html file in siteDir.
type page struct {
	src  string         // path of the file
	meta map[string]any // its front matter, plus "url"
	body string
}

func build() error {
	pages, files, err := readSite()
	if err != nil {
		return err
	}
	templates := newTemplates(pages)

	// Prepare everything before touching outDir, so a mistake
	// doesn't destroy the previous build.
	for _, p := range pages {
		out := outPath(p.src)
		if files[out] != nil {
			return fmt.Errorf("%s: another file already makes %s", p.src, out)
		}
		if files[out], err = render(templates, p); err != nil {
			return fmt.Errorf("%s: %w", p.src, err)
		}
	}

	if err := os.RemoveAll(outDir); err != nil {
		return err
	}
	for path, data := range files {
		dst := filepath.Join(outDir, path)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("built %d pages and copied %d files into %s\n", len(pages), len(files)-len(pages), outDir)
	return nil
}

// readSite reads siteDir. It returns the pages, and the contents of all other
// files by their path in the website.
func readSite() (pages []page, files map[string][]byte, err error) {
	if _, err := os.Stat(siteDir); err != nil {
		return nil, nil, fmt.Errorf("there is no %s folder here", siteDir)
	}
	files = map[string][]byte{}
	err = filepath.WalkDir(siteDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if ext := filepath.Ext(path); ext != ".md" && ext != ".html" {
			files[outPath(path)] = src
			return nil
		}
		meta, body, err := splitFrontMatter(string(src))
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		url := "/" + filepath.ToSlash(outPath(path))
		if filepath.Base(url) == "index.html" {
			url = strings.TrimSuffix(url, "index.html")
		}
		meta["url"] = url
		pages = append(pages, page{src: path, meta: meta, body: body})
		return nil
	})
	return pages, files, err
}

// outPath turns the path of a file in siteDir into its path in the website.
func outPath(src string) string {
	rel := strings.TrimPrefix(src, siteDir+string(filepath.Separator))
	if name, ok := strings.CutSuffix(rel, ".md"); ok {
		return name + ".html"
	}
	return rel
}

// validKey matches names that templates can use.
var validKey = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

// splitFrontMatter separates the YAML between the leading "---" lines from the
// rest. Files without front matter get an empty map.
func splitFrontMatter(src string) (meta map[string]any, body string, err error) {
	meta = map[string]any{}
	src = strings.ReplaceAll(src, "\r\n", "\n")
	rest, ok := strings.CutPrefix(src, "---\n")
	if !ok {
		return meta, src, nil
	}
	// The added newlines let the closing "---" match on the first or last line.
	front, body, ok := strings.Cut("\n"+rest+"\n", "\n---\n")
	if !ok {
		return nil, "", errors.New("front matter is missing its closing ---")
	}
	if err := yaml.Unmarshal([]byte(front), &meta); err != nil {
		return nil, "", fmt.Errorf("front matter: %w", err)
	}
	for key := range meta {
		if !validKey.MatchString(key) {
			return nil, "", fmt.Errorf("front matter: %q can only use letters, digits and _", key)
		}
	}
	// Blank lines in place of the front matter keep line numbers in errors right.
	return meta, strings.Repeat("\n", strings.Count(front, "\n")+2) + body, nil
}

func init() {
	// {{ value|json }} puts a value inside a <script> safely.
	pongo2.RegisterFilter("json", func(in, _ *pongo2.Value) (*pongo2.Value, *pongo2.Error) {
		out, err := json.Marshal(in.Interface())
		if err != nil {
			return nil, &pongo2.Error{Sender: "filter:json", OrigError: err}
		}
		return pongo2.AsSafeValue(string(out)), nil
	})
}

// newTemplates sets up what layouts and pages can use: each other's
// files in layoutsDir, and {% for post in pages("posts") %}.
func newTemplates(pages []page) *pongo2.TemplateSet {
	templates := pongo2.NewSet("ssg", pongo2.NewFSLoader(os.DirFS(layoutsDir)))
	templates.Options.TrimBlocks = true // lines with only a {% %} leave no gap
	templates.Options.LStripBlocks = true
	templates.Globals["pages"] = func(dir string) []map[string]any { return pagesIn(pages, dir) }
	return templates
}

// pagesIn returns the front matter of all pages below dir, newest "date" first.
// Pages without a date come last. The index page of dir itself is left out.
func pagesIn(pages []page, dir string) []map[string]any {
	root := "/"
	if dir = strings.Trim(dir, "/"); dir != "" {
		root += dir + "/"
	}
	var found []map[string]any
	for _, p := range pages {
		if url := p.meta["url"].(string); strings.HasPrefix(url, root) && url != root {
			found = append(found, p.meta)
		}
	}
	slices.SortStableFunc(found, func(a, b map[string]any) int {
		dateA, _ := a["date"].(time.Time)
		dateB, _ := b["date"].(time.Time)
		return dateB.Compare(dateA)
	})
	return found
}

// render makes the finished HTML of one page.
func render(templates *pongo2.TemplateSet, p page) ([]byte, error) {
	isMarkdown := filepath.Ext(p.src) == ".md"
	layout, _ := p.meta["layout"].(string)
	if isMarkdown && layout == "" {
		return nil, errors.New(`front matter must set "layout"`)
	}

	body, err := templates.FromString(p.body)
	if err != nil {
		return nil, explain(err)
	}
	content, err := body.Execute(p.meta)
	if err != nil {
		return nil, explain(err)
	}
	// Templates run first, so what they print can be Markdown too.
	if isMarkdown {
		var b strings.Builder
		if err := markdown.Convert([]byte(content), &b); err != nil {
			return nil, err
		}
		content = b.String()
	}
	content = strings.TrimLeft(content, "\n")
	if layout == "" {
		return []byte(content), nil
	}

	if _, err := os.Stat(filepath.Join(layoutsDir, layout)); err != nil {
		return nil, fmt.Errorf("layout %q not found in %s/", layout, layoutsDir)
	}
	t, err := templates.FromCache(layout)
	if err != nil {
		return nil, explain(err)
	}
	// The layout sees the page's front matter, plus the page itself as "content".
	data := maps.Clone(p.meta)
	data["content"] = pongo2.AsSafeValue(content)
	out, err := t.ExecuteBytes(data)
	if err != nil {
		return nil, explain(err)
	}
	return out, nil
}

// explain shortens a template error to where it is and what is wrong.
func explain(err error) error {
	var e *pongo2.Error
	if !errors.As(err, &e) || e.OrigError == nil || e.Line == 0 {
		return err
	}
	where := fmt.Sprintf("line %d", e.Line)
	if e.Filename != "" && e.Filename != "<string>" {
		where = filepath.Join(layoutsDir, e.Filename) + " " + where
	}
	return fmt.Errorf("%s: %w", where, e.OrigError)
}
