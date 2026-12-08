package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/kayiik/midden/internal/adapter"
	"github.com/kayiik/midden/internal/core"
	"github.com/kayiik/midden/internal/find"
	"github.com/kayiik/midden/internal/index"
	"github.com/kayiik/midden/internal/material"
	"github.com/kayiik/midden/internal/render"
)

// cmdFind searches session TRANSCRIPT CONTENT.
//
// `midden ls` filters by tool, repo, workspace and age -- facts about where a
// session lived. None of them answers "find my work on X", and Title is only
// the first prompt. Measured here: "module-v2" matched zero of 400 titles while
// seven of the forty most recent transcripts contained it.
//
// This is the step that was missing before mining: evidence is searchable once
// mined, and choosing what to mine required searching first.
func cmdFind(args []string) error {
	fs := flag.NewFlagSet("find", flag.ExitOnError)
	limit := fs.Int("limit", 15, "maximum sessions to report")
	offset := fs.Int("offset", 0, "ranked result offset")
	scanMax := fs.Int("scan", 300, "maximum sessions to open")
	days := fs.Int("days", 0, "only sessions updated in the last N days")
	tool := fs.String("tool", "", "restrict to one tool")
	workspace := fs.String("workspace", "", "workspace substring filter")
	repo := fs.String("repo", "", "repository substring filter")
	all := fs.Bool("all", false, "include automated sessions")
	asJSON := fs.Bool("json", false, "machine-readable output")
	if err := fs.Parse(reorderArgs(fs, args)); err != nil {
		return err
	}
	query := fs.Arg(0)
	if strings.TrimSpace(query) == "" || fs.NArg() != 1 || len(query) > 300 {
		return fmt.Errorf("usage: midden find <text> [-days N] [-tool claude] [-limit N]")
	}

	if *limit < 1 || *limit > 100 || *scanMax < 1 || *scanMax > 10000 || *days < 0 || *days > 3650 || *offset < 0 || *offset > 10000 {
		return fmt.Errorf("find requires limit 1..100, scan 1..10000 and non-negative days")
	}
	sc := core.Scope{Days: *days, Workspace: *workspace, Repo: *repo, IncludeNoise: *all}
	if *tool != "" {
		if !core.KnownTool(core.Tool(*tool)) {
			return fmt.Errorf("unknown tool %q", *tool)
		}
		sc.Tools = []core.Tool{core.Tool(*tool)}
	}

	sessions, errs := adapter.Collect(sc)
	for _, e := range errs {
		fmt.Fprintf(os.Stderr, "source store: %v\n", e)
	}

	res, ftsUsed := findFTS(query, sc, *scanMax)
	if !ftsUsed {
		res = find.Sessions(sessions, query, find.Options{
			MaxSessions: *scanMax,
			MaxHits:     *offset + *limit,
		})
	}
	// Hits are a session list: the same filtered, bounded titles as ls.
	for i := range res.Hits {
		res.Hits[i].Session = material.ListSession(res.Hits[i].Session)
	}
	if *offset > len(res.Hits) {
		return fmt.Errorf("offset exceeds ranked search results")
	}
	res.Hits = append([]find.Hit{}, res.Hits[*offset:]...)
	res.Offset = *offset
	page := func() {
		end := *offset + len(res.Hits)
		res.Omitted = max(0, res.Matched-end)
		if end < res.Matched {
			res.NextOffset = &end
		} else {
			res.NextOffset = nil
		}
	}
	page()

	if *asJSON {
		for {
			raw, _ := json.Marshal(res)
			if len(raw) <= 16<<10 {
				break
			}
			if len(res.Hits) <= 1 {
				return fmt.Errorf("one search result exceeds the inline bound")
			}
			res.Hits = res.Hits[:len(res.Hits)-1]
			page()
		}
		return emitMaterial(os.Stdout, true, res)
	}

	if len(res.Hits) == 0 {
		fmt.Printf("\n  no session transcript contains %q\n", query)
		fmt.Printf("  scanned %d of %d sessions\n\n", res.Scanned, len(sessions))
		return nil
	}

	fmt.Printf("\n  SESSIONS MENTIONING %q\n", query)
	fmt.Println("  " + render.Rule(60))
	for _, h := range res.Hits {
		s := h.Session
		fmt.Printf("\n  [%s] %s  %s  %d match(es)\n",
			shortID(s.ID), s.Tool, render.Age(s.Age()), h.Matches)
		// A title is DERIVED FROM THE FIRST PROMPT -- unbounded prose, not a
		// label. Printed whole it buried three results under thousands of
		// characters of instructions.
		if t := clipLine(s.Title, 90); t != "" {
			fmt.Printf("      %s\n", t)
		}
		fmt.Printf("      %s\n", h.Excerpt)
	}

	// The count travels with what it excludes: a bounded scan that reports
	// only its hits reads as a complete answer.
	fmt.Printf("\n  scanned %d session(s)", res.Scanned)
	if res.Skipped > 0 {
		fmt.Printf(", %d not opened (bound reached)", res.Skipped)
	}
	if res.Omitted > 0 {
		fmt.Printf(", %d additional matches omitted after ranking", res.Omitted)
	}
	if res.NextOffset != nil {
		fmt.Printf("; next ranked page: --offset %d", *res.NextOffset)
	}
	if res.Truncated {
		fmt.Printf("; at least one transcript was read in part")
	}
	fmt.Printf("\n  midden show <id>  |  midden brief <id>\n\n")
	return nil
}

func findFTS(query string, sc core.Scope, scanMax int) (find.Result, bool) {
	db, err := index.OpenReadOnly(index.Dir())
	if err != nil {
		return find.Result{Hits: []find.Hit{}, Scanned: 0, Skipped: 0, Truncated: false}, false
	}
	defer db.Close()

	count, err := db.FTSRecordCount()
	if err != nil || count == 0 {
		return find.Result{Hits: []find.Hit{}, Scanned: 0, Skipped: 0, Truncated: false}, false
	}
	rows, err := db.SearchFTS(query, sc, scanMax)
	if err != nil || len(rows) == 0 {
		return find.Result{Hits: []find.Hit{}, Scanned: 0, Skipped: 0, Truncated: false}, false
	}
	sessions, err := db.Sessions(sc)
	if err != nil {
		return find.Result{Hits: []find.Hit{}, Scanned: 0, Skipped: 0, Truncated: false}, false
	}
	byKey := map[string]core.Session{}
	for _, session := range sessions {
		byKey[string(session.Tool)+":"+session.ID] = session
	}

	hits := map[string]*find.Hit{}
	for _, row := range rows {
		session, ok := byKey[string(row.Tool)+":"+row.SessionID]
		if !ok {
			continue
		}
		key := string(row.Tool) + ":" + row.SessionID
		hit := hits[key]
		if hit == nil {
			session = material.ListSession(session)
			hit = &find.Hit{Session: session, Matches: 0, Excerpt: ""}
			hits[key] = hit
		}
		hit.Matches++
		if hit.Excerpt == "" {
			flat := strings.Join(strings.Fields(row.Body), " ")
			hit.Excerpt = clipLine(flat, 160)
		}
		if row.RecordIndex >= 0 {
			index := row.RecordIndex
			hit.RecordIndex = &index
		}
		hit.RecordSelector = fmt.Sprintf("%s:%s:%d", row.Tool, row.SessionID, row.RecordIndex)
	}
	if len(hits) == 0 {
		return find.Result{Hits: []find.Hit{}, Scanned: len(sessions), Skipped: 0, Truncated: false}, false
	}
	out := make([]find.Hit, 0, len(hits))
	for _, hit := range hits {
		out = append(out, *hit)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Matches != out[j].Matches {
			return out[i].Matches > out[j].Matches
		}
		if !out[i].Session.Updated.Equal(out[j].Session.Updated) {
			return out[i].Session.Updated.After(out[j].Session.Updated)
		}
		return string(out[i].Session.Tool)+out[i].Session.ID < string(out[j].Session.Tool)+out[j].Session.ID
	})
	return find.Result{
		Hits: out, Scanned: len(sessions), Skipped: 0, Truncated: false,
		Matched: len(out),
	}, true
}

// clipLine renders untrusted prose as one bounded line.
func clipLine(s string, n int) string {
	flat := strings.Join(strings.Fields(s), " ")
	if len(flat) <= n {
		return flat
	}
	for n > 0 && !utf8.RuneStart(flat[n]) {
		n--
	}
	return flat[:n] + "…"
}
