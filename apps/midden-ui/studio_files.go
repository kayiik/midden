package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

type projectOutput struct {
	Path     string `json:"path"`
	Kind     string `json:"kind"`
	Receipt  string `json:"receipt,omitempty"`
	Manifest string `json:"manifest"`
	Sources  string `json:"sources"`
}

func (a *App) serveProject(w http.ResponseWriter, r *http.Request) {
	q, err := coreQuery(r, "repo")
	if err != nil {
		apiError(w, 400, err.Error())
		return
	}
	repo := q.Get("repo")
	if len(repo) > 1024 {
		apiError(w, 400, "repository filter is too long")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	args := []string{"ls", "--json", "--limit", "100", "--days", "0"}
	if repo != "" {
		args = append(args, "--repo="+repo)
	}
	out, err := a.runCore(ctx, args)
	if err != nil || out.StdoutClipped {
		apiError(w, 502, "project sessions could not be read")
		return
	}
	var inventory struct {
		Sessions []struct{ Tool, ID string }
		Next     *int `json:"next_offset"`
	}
	if json.Unmarshal([]byte(out.Stdout), &inventory) != nil {
		apiError(w, 502, "invalid Core session inventory")
		return
	}
	selected := map[string]bool{}
	for _, session := range inventory.Sessions {
		selected[session.Tool+":"+session.ID] = true
	}
	collections, err := a.findCollections(ctx)
	if err != nil {
		apiError(w, 400, err.Error())
		return
	}
	matching := []string{}
	for _, path := range collections {
		name, err := a.path(filepath.ToSlash(filepath.Join(path, "manifest.json")))
		if err != nil {
			continue
		}
		raw, err := readBounded(name, 1<<20)
		if err != nil {
			continue
		}
		var manifest struct {
			Sources []struct {
				Source struct {
					Tool string `json:"tool"`
					ID   string `json:"session_id"`
				}
			}
		}
		if json.Unmarshal(raw, &manifest) != nil {
			continue
		}
		matches := repo == ""
		for _, source := range manifest.Sources {
			matches = matches || selected[source.Source.Tool+":"+source.Source.ID]
		}
		if matches {
			matching = append(matching, path)
		}
	}
	files, err := a.Files()
	if err != nil {
		apiError(w, 400, err.Error())
		return
	}
	outputs := []projectOutput{}
	for _, file := range files {
		if filepath.Base(file.Path) != "deliverables.json" {
			continue
		}
		content, err := a.ReadFile(file.Path)
		if err != nil {
			continue
		}
		var manifest struct {
			Schema, Sources string
			Outputs         []struct{ Path, Kind, Receipt string }
		}
		if json.Unmarshal([]byte(content.Content), &manifest) != nil || manifest.Schema != "midden.deliverables/v1" || len(manifest.Outputs) > 100 {
			continue
		}
		base := filepath.Dir(filepath.FromSlash(file.Path))
		source := filepath.ToSlash(filepath.Clean(filepath.Join(base, filepath.FromSlash(manifest.Sources))))
		if manifest.Sources == "" || !corePathMember(matching, source) {
			continue
		}
		for _, entry := range manifest.Outputs {
			path := filepath.ToSlash(filepath.Clean(filepath.Join(base, filepath.FromSlash(entry.Path))))
			if entry.Path == "" {
				continue
			}
			if _, err := a.path(path); err != nil {
				continue
			}
			receipt := ""
			if entry.Receipt != "" {
				candidate := filepath.ToSlash(filepath.Clean(filepath.Join(base, filepath.FromSlash(entry.Receipt))))
				if _, err := a.path(candidate); err == nil {
					receipt = candidate
				}
			}
			outputs = append(outputs, projectOutput{Path: path, Kind: entry.Kind, Receipt: receipt, Manifest: file.Path, Sources: source})
		}
	}
	respond(w, map[string]any{"repo": repo, "sessions": json.RawMessage(out.Stdout), "collections": matching, "outputs": outputs, "partial": inventory.Next != nil || len(collections) >= collectionLimit,
		"basis": "Associations use declared collection source IDs and deliverables manifests. Integrity is checked separately; unassociated files remain in Files."})
}

func corePathMember(paths []string, want string) bool {
	for _, path := range paths {
		if path == want {
			return true
		}
	}
	return false
}

func (a *App) serveSnapshot(w http.ResponseWriter, r *http.Request) {
	var input struct{ Path, Sources string }
	if !decode(w, r, &input) {
		return
	}
	source, err := a.path(input.Path)
	if err != nil {
		apiError(w, 400, err.Error())
		return
	}
	if input.Sources != "" {
		if _, err := coreRelative("sources", input.Sources); err != nil {
			apiError(w, 400, err.Error())
			return
		}
		if err := a.writePath(input.Sources); err != nil {
			apiError(w, 400, err.Error())
			return
		}
	}
	file, err := os.Open(source)
	if err != nil {
		apiError(w, 400, err.Error())
		return
	}
	defer file.Close()
	before, err := file.Stat()
	if err != nil || before.Size() > 64<<20 {
		apiError(w, 400, "snapshot file exceeds 64 MiB")
		return
	}
	version := "versions/" + time.Now().UTC().Format("20060102-150405") + "-" + randomID()[:8]
	name := filepath.ToSlash(filepath.Join(version, filepath.Base(source)))
	if err := a.newDestination(name); err != nil {
		apiError(w, 400, err.Error())
		return
	}
	root, err := os.OpenRoot(a.paths.Files)
	if err != nil {
		apiError(w, 400, err.Error())
		return
	}
	defer root.Close()
	if err := root.MkdirAll(filepath.FromSlash(version), 0700); err != nil {
		apiError(w, 400, err.Error())
		return
	}
	copy, err := root.OpenFile(filepath.FromSlash(name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		apiError(w, 400, err.Error())
		return
	}
	digest := sha256.New()
	n, err := io.Copy(io.MultiWriter(copy, digest), io.LimitReader(file, (64<<20)+1))
	closeErr := copy.Close()
	after, statErr := file.Stat()
	if err != nil || closeErr != nil || statErr != nil || n != before.Size() || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		apiError(w, 409, "file changed or snapshot failed; review retained bytes before retrying")
		return
	}
	receipt := ""
	if input.Sources != "" {
		receipt = version + "/receipt.json"
		ctx, cancel := context.WithTimeout(r.Context(), coreRequestTimeout)
		defer cancel()
		args := []string{"receipt", name, "--sources", input.Sources, "--out", receipt, "--json"}
		if err := a.validateCoreArgs(args); err != nil {
			apiError(w, 400, err.Error())
			return
		}
		if result, err := a.runCore(ctx, args); err != nil {
			apiError(w, 409, "snapshot retained, but evidence receipt failed: "+coreFailure(result))
			return
		}
	}
	metadata := map[string]any{"schema": "midden.revision/v1", "source": filepath.ToSlash(input.Path), "snapshot": name, "sha256": hex.EncodeToString(digest.Sum(nil)), "bytes": n,
		"created": time.Now().UTC(), "receipt": receipt, "sources": input.Sources, "source_notes_base": filepath.ToSlash(filepath.Dir(input.Path)),
		"notice": "Snapshot preserves bytes. Relative links retain their original work-area base; the optional receipt binds the saved copy to its evidence pack."}
	meta, err := json.MarshalIndent(metadata, "", "  ")
	if err != nil {
		apiError(w, 500, err.Error())
		return
	}
	metadataFile, err := root.OpenFile(filepath.FromSlash(version+"/revision.json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		apiError(w, 409, "snapshot retained, but revision metadata could not be created")
		return
	}
	_, err = metadataFile.Write(append(meta, '\n'))
	closeErr = metadataFile.Close()
	if err != nil || closeErr != nil {
		apiError(w, 409, "snapshot retained, but revision metadata could not be written")
		return
	}
	a.emit(Event{Type: "files_changed"})
	respond(w, metadata)
}
