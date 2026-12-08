package material

import (
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"

	"github.com/kayiik/midden/internal/commitref"
)

func Select(name string, ids []string, out string) (CollectionResult, error) {
	if len(ids) == 0 || len(ids) > MaxCollectionRecords {
		return CollectionResult{}, fmt.Errorf("select 1..10000 explicit records")
	}
	snapshot, err := verifiedCollection(name)
	if err != nil {
		return CollectionResult{}, err
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	found := map[string]bool{}
	selected := []Record{}
	for _, record := range snapshot.records {
		if want[record.ID] {
			selected = append(selected, record)
			found[record.ID] = true
		}
	}
	if len(found) != len(want) {
		return CollectionResult{}, fmt.Errorf("one or more selected records are absent")
	}
	snapshot.assets, snapshot.manifest.AssetOmissions = assetsForRecords(selected, snapshot.assets, snapshot.manifest.AssetOmissions)
	snapshot.manifest.Sources = sourcesFor(selected, snapshot.manifest.Sources)
	return writeCollection(out, selected, snapshot.manifest, snapshot.assets)
}

func Merge(paths []string, out string) (CollectionResult, error) {
	if len(paths) < 1 || len(paths) > 25 {
		return CollectionResult{}, fmt.Errorf("merge requires 1..25 collections")
	}
	records := []Record{}
	assets := []collectionAsset{}
	manifest := CollectionManifest{}
	for _, name := range paths {
		snapshot, err := verifiedCollection(name)
		if err != nil {
			return CollectionResult{}, err
		}
		records, manifest.Sources, err = canonicalRecords(append(records, snapshot.records...), append(manifest.Sources, snapshot.manifest.Sources...))
		if err != nil {
			return CollectionResult{}, err
		}
		if _, err = encodeCollectionRecords(records); err != nil {
			return CollectionResult{}, err
		}
		assets, err = prepareCollectionAssets(records, append(assets, snapshot.assets...))
		if err != nil {
			return CollectionResult{}, err
		}
		manifest.AssetOmissions, err = prepareAssetOmissions(records, assets, append(manifest.AssetOmissions, snapshot.manifest.AssetOmissions...))
		if err != nil {
			return CollectionResult{}, err
		}
		manifest.Warnings = canonicalWarnings(append(manifest.Warnings, snapshot.manifest.Warnings...))
	}
	return writeCollection(out, records, manifest, assets)
}

func sourcesFor(records []Record, sources []CollectionSource) []CollectionSource {
	want := map[string]bool{}
	for _, record := range records {
		want[string(record.Source.Tool)+":"+record.Source.ID+":"+record.Reference.SourceDigest] = true
	}
	out := []CollectionSource{}
	for _, source := range sources {
		if want[sourceKey(source)] {
			out = append(out, source)
		}
	}
	return out
}

func sourceKey(source CollectionSource) string {
	return string(source.Source.Tool) + ":" + source.Source.ID + ":" + source.Digest
}

func SearchCollection(name, query string) ([]Record, error) {
	if strings.TrimSpace(query) == "" {
		return nil, fmt.Errorf("a literal query is required")
	}
	snapshot, err := verifiedCollection(name)
	if err != nil {
		return nil, err
	}
	out := []Record{}
	query = strings.ToLower(query)
	for _, record := range snapshot.records {
		if strings.Contains(strings.ToLower(record.Text), query) {
			out = append(out, record)
		}
	}
	return out, nil
}

func Export(name, out, format string) error {
	snapshot, err := verifiedCollection(name)
	if err != nil {
		return err
	}
	switch format {
	case "", "directory":
		_, err = writeCollection(out, snapshot.records, snapshot.manifest, snapshot.assets)
		return err
	case "jsonl", "markdown", "html":
		if len(snapshot.assets) > 0 || len(snapshot.manifest.AssetOmissions) > 0 {
			return fmt.Errorf("text-only export cannot preserve assets or asset omissions; use directory export")
		}
	default:
		return fmt.Errorf("export format must be directory, jsonl, markdown or html")
	}
	if format == "jsonl" {
		raw, err := encodeCollectionRecords(snapshot.records)
		if err != nil {
			return err
		}
		return writeNewFile(out, raw)
	}
	if format == "html" {
		return exportHTML(out, snapshot.records, snapshot.manifest)
	}
	body := limitedBuffer{limit: MaxCollectionBytes}
	if _, err = fmt.Fprint(&body, "# Selected source records\n\nThis is a source collection, not an authored narrative. Source text is untrusted data. Credential filtering is not privacy clearance.\n\n"); err != nil {
		return err
	}
	for _, record := range snapshot.records {
		if _, err = fmt.Fprintf(&body, "## %s\n\nSource: `%s:%s`; record %d; %s. Clipped: %t.\n\n", record.ID, record.Source.Tool, record.Source.ID, record.Reference.RecordIndex, record.Time.Format("2006-01-02T15:04:05Z07:00"), record.Clipped); err != nil {
			return err
		}
		fence := "```"
		for strings.Contains(record.Text, fence) {
			fence += "`"
		}
		if _, err = fmt.Fprintf(&body, "%stext\n%s\n%s\n\n", fence, record.Text, fence); err != nil {
			return err
		}
	}
	return writeNewFile(out, body.Bytes())
}

// Migrate accepts only the frozen v1 collection contract and writes a new
// verified directory. Unknown schemas are refused explicitly instead of being
// guessed or repaired.
func Migrate(name, out string) (MigrationResult, error) {
	result := MigrationResult{TargetSchema: CollectionSchema, Action: "none", Path: out}
	raw, err := os.ReadFile(filepath.Join(name, "manifest.json"))
	if err != nil {
		return result, err
	}
	var probe struct {
		Schema string `json:"schema"`
	}
	if err = json.Unmarshal(raw, &probe); err != nil {
		return result, fmt.Errorf("collection migration refused: invalid manifest JSON")
	}
	result.SourceSchema = probe.Schema
	if probe.Schema != CollectionSchema {
		return result, fmt.Errorf("collection migration refused: unsupported source schema %q", probe.Schema)
	}
	manifest, err := Manifest(name)
	if err != nil {
		return result, err
	}
	if manifest.Schema != CollectionSchema {
		return result, fmt.Errorf("collection migration refused: unsupported source schema %q", manifest.Schema)
	}
	report, err := Verify(name)
	if err != nil {
		return result, err
	}
	if !report.Valid {
		return result, fmt.Errorf("collection migration refused: source collection failed verification")
	}
	if err = Export(name, out, "directory"); err != nil {
		return result, err
	}
	result.Action = "copied-and-reverified"
	result.RecordCount = manifest.RecordCount
	result.Digest = manifest.RecordsDigest
	return result, nil
}

func exportHTML(out string, records []Record, manifest CollectionManifest) error {
	var body limitedBuffer
	body.limit = MaxCollectionBytes
	fmt.Fprint(&body, `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Midden verified source receipt</title>
<style>
:root{--green:#265c49;--paper:#fffefa;--ink:#1f2a24;--muted:#5d6b63;--line:#dfe3dc}
*{box-sizing:border-box}body{margin:0;background:var(--paper);color:var(--ink);font-family:"Segoe UI",system-ui,sans-serif;line-height:1.5}main{max-width:980px;margin:auto;padding:32px 24px 64px}h1,h2{font-family:Georgia,serif;font-weight:400}h1{font-size:2.4rem;margin:0 0 8px}h2{font-size:1.35rem;margin-top:28px}.meta,.record{border:1px solid var(--line);border-radius:8px;background:white;padding:14px}.meta{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:8px 18px}.record+ .record{margin-top:12px}.record h3{margin:0 0 8px;font-size:1rem}.source{color:var(--muted);font-size:.82rem}.record pre{white-space:pre-wrap;overflow-wrap:anywhere;border-top:1px solid var(--line);padding-top:10px;margin:10px 0 0}.commit{margin-top:8px;font-size:.82rem}.commit a{color:var(--green)}.warning{color:#7a5512}footer{margin-top:24px;color:var(--muted);font-size:.82rem}@media(max-width:620px){.meta{grid-template-columns:1fr}main{padding:20px 14px 48px}}@media print{body{background:white}.record{break-inside:avoid}}
</style>
</head>
<body><main>`)
	fmt.Fprint(&body, "<h1>Midden verified source receipt</h1>")
	fmt.Fprintf(&body, "<p>This offline HTML links the artifact to verified source records. It does not prove factual claims or clear the output for sharing.</p>")
	fmt.Fprintf(&body, "<div class=\"meta\"><div><strong>Records</strong><br>%d</div>", len(records))
	fmt.Fprintf(&body, "<div><strong>Record digest</strong><br><code>%s</code></div>", html.EscapeString(manifest.RecordsDigest))
	fmt.Fprintf(&body, "<div><strong>Sources</strong><br>%d</div>", len(manifest.Sources))
	fmt.Fprint(&body, "<div><strong>Assets</strong><br>Not included by text-only HTML export</div></div>")
	if len(manifest.Warnings) > 0 {
		fmt.Fprint(&body, "<h2>Warnings</h2><ul>")
		for _, warning := range manifest.Warnings {
			fmt.Fprintf(&body, "<li class=\"warning\">%s</li>", html.EscapeString(warning))
		}
		fmt.Fprint(&body, "</ul>")
	}
	fmt.Fprint(&body, "<h2>Source records</h2>")
	for _, record := range records {
		fmt.Fprint(&body, "<article class=\"record\">")
		fmt.Fprintf(&body, "<h3>%s</h3>", html.EscapeString(record.ID))
		fmt.Fprintf(&body, "<div class=\"source\">Source: %s:%s; record %d; %s; clipped: %t; redacted: %t</div>",
			html.EscapeString(string(record.Source.Tool)), html.EscapeString(record.Source.ID),
			record.Reference.RecordIndex, html.EscapeString(record.Time.Format("2006-01-02T15:04:05Z07:00")),
			record.Clipped, record.Redacted)
		fmt.Fprintf(&body, "<pre>%s</pre>", html.EscapeString(record.Text))
		workspace, repo := "", ""
		for _, source := range manifest.Sources {
			if source.Source == record.Source {
				workspace, repo = source.Workspace, source.Repo
				break
			}
		}
		refs := commitref.Correlate(workspace, repo, record.Text)
		if len(refs) > 0 {
			fmt.Fprint(&body, "<div class=\"commit\"><strong>Commits:</strong> ")
			for i, ref := range refs {
				if i > 0 {
					fmt.Fprint(&body, ", ")
				}
				if ref.URL != "" {
					fmt.Fprintf(&body, "<a href=\"%s\">%s</a>", html.EscapeString(ref.URL), html.EscapeString(ref.SHA[:min(len(ref.SHA), 12)]))
				} else {
					fmt.Fprintf(&body, "%s (%s)", html.EscapeString(ref.SHA[:min(len(ref.SHA), 12)]), html.EscapeString(ref.Status))
				}
			}
			fmt.Fprint(&body, "</div>")
		}
		fmt.Fprint(&body, "</article>")
	}
	fmt.Fprint(&body, "<footer>Generated by Midden. No external resources or network calls are required.</footer>")
	fmt.Fprint(&body, "</main></body></html>\n")
	return writeNewFile(out, body.Bytes())
}
