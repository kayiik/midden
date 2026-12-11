package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func (a *App) coreUsageSummary(_ http.ResponseWriter, r *http.Request, _ string) (coreRequest, error) {
	q, err := coreQuery(r, "tool", "days", "workspace", "repo", "all", "offset", "limit", "scan")
	if err != nil {
		return coreRequest{}, err
	}
	c := coreArgs{list: []string{"usage", "summary", "--json"}}
	c.tool(q.Get("tool"), false)
	c.filter("--workspace", "workspace", q.Get("workspace"))
	c.filter("--repo", "repo", q.Get("repo"))
	c.queryBool("--all", "all", q.Get("all"))
	c.queryNumber("--days", "days", q.Get("days"), 0, 3650)
	c.queryNumber("--offset", "offset", q.Get("offset"), 0, 100000)
	c.queryNumber("--limit", "limit", q.Get("limit"), 1, 100)
	c.queryNumber("--scan", "scan", q.Get("scan"), 1, 10000)
	return c.request()
}

func (a *App) coreUsageOutcome(w http.ResponseWriter, r *http.Request, _ string) (coreRequest, error) {
	var input struct {
		Name, Tool, Workspace, Repo string
		Days, Scan                  *int
		All                         bool
	}
	if err := decodeCore(w, r, &input); err != nil {
		return coreRequest{}, err
	}
	c := coreArgs{list: []string{"usage", "outcome", "--json"}}
	c.text("--name", "name", input.Name, 1, 200)
	c.tool(input.Tool, false)
	c.filter("--workspace", "workspace", input.Workspace)
	c.filter("--repo", "repo", input.Repo)
	c.number("--days", "days", input.Days, 0, 3650)
	c.number("--scan", "scan", input.Scan, 1, 10000)
	if input.All {
		c.add("--all")
	}
	return c.request()
}

func (a *App) coreContextPack(w http.ResponseWriter, r *http.Request, _ string) (coreRequest, error) {
	var input struct {
		Collection, Privacy, Out string
		Budget                   *int
	}
	if err := decodeCore(w, r, &input); err != nil {
		return coreRequest{}, err
	}
	c := coreArgs{list: []string{"context", "pack", "--json"}}
	c.relative("--collection", "collection", input.Collection)
	c.number("--budget", "budget", input.Budget, 1, 1048576)
	if input.Privacy != "public" && input.Privacy != "team" && input.Privacy != "private" {
		c.fail("privacy must be public, team or private")
	} else {
		c.text("--privacy", "privacy", input.Privacy, 1, 20)
	}
	c.destination(a, input.Out)
	return c.request()
}

func (a *App) coreSkillBundle(w http.ResponseWriter, r *http.Request, _ string) (coreRequest, error) {
	var input struct {
		Collection, Skill, Out string
	}
	if err := decodeCore(w, r, &input); err != nil {
		return coreRequest{}, err
	}
	skill := strings.TrimSpace(input.Skill)
	if skill != "" && a.opts.Skills != "" {
		direct := filepath.Join(a.opts.Skills, skill, "SKILL.md")
		if _, err := os.Stat(direct); os.IsNotExist(err) {
			var alt string
			if strings.HasPrefix(skill, "midden-") {
				alt = strings.TrimPrefix(skill, "midden-")
			} else {
				alt = "midden-" + skill
			}
			if _, err2 := os.Stat(filepath.Join(a.opts.Skills, alt, "SKILL.md")); err2 == nil {
				skill = alt
			}
		}
	}
	c := coreArgs{list: []string{"skill", "bundle", "--json"}}
	c.relative("--collection", "collection", input.Collection)
	c.text("--name", "skill", skill, 1, 100)
	if a.opts.Skills != "" {
		c.add("--skills", a.opts.Skills)
	}
	c.destination(a, input.Out)
	return c.request()
}

func (a *App) coreFlowBundle(w http.ResponseWriter, r *http.Request, _ string) (coreRequest, error) {
	var input struct {
		Collection, Intent, Out string
	}
	if err := decodeCore(w, r, &input); err != nil {
		return coreRequest{}, err
	}
	c := coreArgs{list: []string{"flow", "bundle", "--json"}}
	c.relative("", "intent", input.Intent)
	c.relative("--collection", "collection", input.Collection)
	c.destination(a, input.Out)
	return c.request()
}

func (a *App) coreCorpusExport(w http.ResponseWriter, r *http.Request, _ string) (coreRequest, error) {
	var input struct {
		Collection, Privacy, Out string
		Seed                     *int
	}
	if err := decodeCore(w, r, &input); err != nil {
		return coreRequest{}, err
	}
	c := coreArgs{list: []string{"corpus", "export", "--json"}}
	c.relative("--collection", "collection", input.Collection)
	if input.Privacy != "public" && input.Privacy != "team" && input.Privacy != "private" {
		c.fail("privacy must be public, team or private")
	} else {
		c.text("--privacy", "privacy", input.Privacy, 1, 20)
	}
	if input.Seed != nil {
		c.number("--seed", "seed", input.Seed, -2147483648, 2147483647)
	}
	c.destination(a, input.Out)
	return c.request()
}

func (a *App) coreStyle(_ http.ResponseWriter, r *http.Request, _ string) (coreRequest, error) {
	if _, err := coreQuery(r); err != nil {
		return coreRequest{}, err
	}
	return coreRequest{args: []string{"style", "show", "--json"}}, nil
}

func (a *App) coreStyleInit(w http.ResponseWriter, r *http.Request, _ string) (coreRequest, error) {
	var input struct {
		Out string `json:"out"`
	}
	if err := decodeCore(w, r, &input); err != nil {
		return coreRequest{}, err
	}
	c := coreArgs{list: []string{"style", "init", "--json"}}
	c.destination(a, input.Out)
	return c.request()
}

func (a *App) coreShareSafe(w http.ResponseWriter, r *http.Request, _ string) (coreRequest, error) {
	var input struct {
		Paths         []string `json:"paths"`
		Limit, Offset *int
	}
	if err := decodeCore(w, r, &input); err != nil {
		return coreRequest{}, err
	}
	c := coreArgs{list: []string{"share-safe", "--json"}}
	if len(input.Paths) < 1 || len(input.Paths) > 16 {
		return coreRequest{}, fmt.Errorf("choose 1..16 output files or evidence directories")
	}
	c.number("--limit", "limit", input.Limit, 1, 40)
	c.number("--offset", "offset", input.Offset, 0, 100000)
	for _, path := range input.Paths {
		c.relative("", "path", path)
	}
	request, err := c.request()
	request.verdict = true
	return request, err
}

func (a *App) coreReceipt(w http.ResponseWriter, r *http.Request, _ string) (coreRequest, error) {
	var input struct{ Path, Sources, Out string }
	if err := decodeCore(w, r, &input); err != nil {
		return coreRequest{}, err
	}
	c := coreArgs{list: []string{"receipt", "--json"}}
	c.relative("", "artifact", input.Path)
	c.relative("--sources", "sources", input.Sources)
	c.destination(a, input.Out)
	return c.request()
}

func (a *App) coreReceiptVerify(_ http.ResponseWriter, r *http.Request, _ string) (coreRequest, error) {
	q, err := coreQuery(r, "path")
	if err != nil {
		return coreRequest{}, err
	}
	c := coreArgs{list: []string{"receipt", "verify", "--json"}}
	c.relative("", "receipt", q.Get("path"))
	request, err := c.request()
	request.verdict = true
	return request, err
}

func (a *App) coreReplay(w http.ResponseWriter, r *http.Request, _ string) (coreRequest, error) {
	var input struct {
		Collection, View, Out string
		Records               []string
		Limit                 *int
	}
	if err := decodeCore(w, r, &input); err != nil {
		return coreRequest{}, err
	}
	if (input.Collection == "") == (input.View == "") {
		return coreRequest{}, fmt.Errorf("choose one collection or pinned view")
	}
	c := coreArgs{list: []string{"replay", "--json"}}
	if input.Collection != "" {
		c.relative("--collection", "collection", input.Collection)
	} else {
		c.id("--view", "view", input.View)
	}
	if len(input.Records) > 200 {
		c.fail("select at most 200 retained record IDs")
	}
	for _, id := range input.Records {
		c.id("--record", "record", id)
	}
	c.number("--limit", "limit", input.Limit, 1, 200)
	c.destination(a, input.Out)
	return c.request()
}

func (a *App) coreVideoPlan(w http.ResponseWriter, r *http.Request, _ string) (coreRequest, error) {
	var input struct{ Manifest, Out, VideoOut string }
	if err := decodeCore(w, r, &input); err != nil {
		return coreRequest{}, err
	}
	c := coreArgs{list: []string{"video", "plan", "--json"}}
	c.relative("", "manifest", input.Manifest)
	c.destination(a, input.Out)
	path, err := coreRelative("videoOut", input.VideoOut)
	if c.check(err) && c.check(a.newDestination(path)) {
		c.add("--video-out", path)
	}
	return c.request()
}
