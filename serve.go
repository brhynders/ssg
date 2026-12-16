package main

import (
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

const pollInterval = 300 * time.Millisecond

// version identifies the latest successful build. Pages are served with the
// version they came from, and reload once it is no longer the current one.
var version atomic.Int64

// serve builds the site, serves it on addr, and rebuilds when a source changes.
func serve(addr string) error {
	last := snapshot()
	rebuild()
	go func() {
		for {
			time.Sleep(pollInterval)
			if now := snapshot(); now != last {
				last = now
				rebuild()
			}
		}
	}()

	http.HandleFunc("/_reload", handleReload)
	http.HandleFunc("/", handlePage)
	fmt.Printf("serving http://%s\n", addr)
	return http.ListenAndServe(addr, nil)
}

// rebuild reports errors instead of returning them, so the server keeps
// serving the last good build while you fix the mistake.
func rebuild() {
	if err := build(); err != nil {
		fmt.Fprintln(os.Stderr, "ssg:", err)
		return
	}
	version.Store(time.Now().UnixNano())
}

// snapshot fingerprints all source files by path, size and modification time.
func snapshot() string {
	var b strings.Builder
	for _, dir := range []string{siteDir, layoutsDir} {
		filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil // a missing file or folder is simply not in the snapshot
			}
			if info, err := d.Info(); err == nil {
				fmt.Fprintln(&b, path, info.Size(), info.ModTime().UnixNano())
			}
			return nil
		})
	}
	return b.String()
}

// handlePage serves outDir, adding the reload script to HTML pages. The script
// is only added to responses, never to the files on disk. Pages inside an iframe
// don't connect: the outer page reloads them, and browsers limit connections.
func handlePage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")

	name := r.URL.Path
	if strings.HasSuffix(name, "/") {
		name += "index.html"
	}
	if path.Ext(name) == ".html" {
		v := version.Load()
		page, err := fs.ReadFile(os.DirFS(outDir), strings.TrimPrefix(name, "/"))
		if err == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(page)
			fmt.Fprintf(w, `<script>if (parent === window) new EventSource("/_reload?v=%d").onmessage = () => location.reload()</script>`, v)
			return
		}
	}
	http.FileServer(http.Dir(outDir)).ServeHTTP(w, r)
}

// handleReload holds the connection open until the page's version is outdated.
func handleReload(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	http.NewResponseController(w).Flush()
	for r.FormValue("v") == fmt.Sprint(version.Load()) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(pollInterval):
		}
	}
	fmt.Fprint(w, "data: reload\n\n")
}
