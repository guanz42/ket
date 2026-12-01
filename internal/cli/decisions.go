package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"

	"ket/internal/snapshot"
	"ket/schemas/v2"
)

type decision struct {
	ID              string   `json:"decision_id"`
	Document        string   `json:"document"`
	Status          string   `json:"status"`
	DecisionKind    string   `json:"decision_kind"`
	Provenance      string   `json:"provenance"`
	SourceQuestions []string `json:"source_questions,omitempty"`
	Capabilities    []string `json:"capabilities"`
	Contracts       []string `json:"contracts"`
	Evidence        []struct {
		System    string `json:"system"`
		Reference string `json:"reference"`
	} `json:"review_evidence"`
	Supersedes []string `json:"supersedes"`
	Path       string   `json:"-"`
	Metadata   string   `json:"-"`
}

func (d decision) lacksOralEvidence(questions map[string]questionRecord) bool {
	if d.DecisionKind != "product" || d.Provenance != "oral_recorded" || len(d.Evidence) != 0 {
		return false
	}
	for _, id := range d.SourceQuestions {
		if q := questions[id]; q.Status == "answered" && q.Answer != nil {
			return false
		}
	}
	return true
}

func (a *invocation) decisions(
	r snapshot.SnapshotReader,
	cfg configuration,
	read func(snapshot.SnapshotReader, string) (snapshot.Content, error),
) map[string]decision {
	dir := cfg.Knowledge.Decisions
	decisions := map[string]decision{}
	root, err := r.Stat(a, dir)
	if errors.Is(err, fs.ErrNotExist) {
		return decisions
	}
	if err != nil {
		a.readProblem(dir, err)
		return decisions
	}
	if root.Kind != snapshot.Directory {
		a.problem(1, "KET_PATH_UNSAFE", dir, fmt.Errorf("expected decisions directory, found %s", root.Kind))
		return decisions
	}
	duplicates := map[string]bool{}
	a.walk(r, dir, func(entry snapshot.Entry) error {
		if entry.Kind != snapshot.File || !strings.HasSuffix(entry.Path, ".meta.json") {
			return nil
		}
		data, err := read(r, entry.Path)
		if err != nil {
			if !errors.Is(err, errContextLimit) {
				a.readProblem(entry.Path, err)
			}
			return nil
		}
		var item decision
		if err := a.decode(v2.ADR, data.Bytes, &item); err != nil {
			a.schemaError(1, "KET_SCHEMA_INVALID", entry.Path, err)
			return nil
		}
		item.Metadata = entry.Path
		item.Path = path.Join(path.Dir(entry.Path), item.Document)
		expected := strings.TrimSuffix(path.Base(entry.Path), ".meta.json") + ".md"
		if item.Document != expected || !safeDocument(item.Path) {
			a.problem(1, "KET_LINK_BROKEN", entry.Path, fmt.Errorf("ADR document must be %q", expected))
			return nil
		}
		if !a.checkFile(r, item.Path, "KET_LINK_BROKEN") {
			return nil
		}
		if _, exists := decisions[item.ID]; exists {
			a.problem(1, "KET_SCHEMA_INVALID", entry.Path, fmt.Errorf("duplicate decision ID %q", item.ID))
			duplicates[item.ID] = true
		}
		decisions[item.ID] = item
		return nil
	})
	for id := range duplicates {
		delete(decisions, id)
	}
	byPath := map[string]decision{}
	cyclic := map[string]bool{}
	graph := map[string][]string{}
	for _, id := range sortedKeys(decisions) {
		item := decisions[id]
		graph[id] = item.Supersedes
		for _, target := range item.Supersedes {
			if _, ok := decisions[target]; !ok {
				a.problem(1, "KET_LINK_BROKEN", item.Metadata, fmt.Errorf("superseded decision %q is missing", target))
			}
		}
	}
	findCycles(graph, func(id string) {
		item := decisions[id]
		cyclic[id] = true
		a.problem(1, "KET_SCHEMA_INVALID", item.Metadata, fmt.Errorf("decision %q has a cyclic supersedes relation", id))
	})
	superseded := map[string]bool{}
	for _, id := range sortedKeys(decisions) {
		item := decisions[id]
		if item.Status != "proposed" {
			for _, old := range item.Supersedes {
				superseded[old] = true
			}
		}
	}
	for _, id := range sortedKeys(decisions) {
		item := decisions[id]
		if item.Status == "accepted" && (superseded[id] || cyclic[id]) {
			item.Status = "superseded"
		}
		byPath[item.Path] = item
	}
	return byPath
}

func decisionMatches(item decision, record taskRecord) bool {
	for _, key := range item.Capabilities {
		if slices.Contains(record.Capabilities, key) {
			return true
		}
	}
	for _, key := range item.Contracts {
		if slices.Contains(record.Contracts, key) {
			return true
		}
	}
	return false
}

func findCycles(graph map[string][]string, report func(string)) {
	state := map[string]uint8{}
	stack := []string{}
	reported := map[string]bool{}
	var visit func(string)
	visit = func(name string) {
		if state[name] == 2 {
			return
		}
		if state[name] == 1 {
			for _, item := range stack[slices.Index(stack, name):] {
				if !reported[item] {
					report(item)
					reported[item] = true
				}
			}
			return
		}
		state[name] = 1
		stack = append(stack, name)
		for _, target := range graph[name] {
			visit(target)
		}
		stack = stack[:len(stack)-1]
		state[name] = 2
	}
	for _, name := range sortedKeys(graph) {
		visit(name)
	}
}

func (a *invocation) walk(r snapshot.SnapshotReader, dir string, visit func(snapshot.Entry) error) {
	if _, err := r.Stat(a, dir); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			a.readProblem(dir, err)
		}
		return
	}
	err := r.Walk(a, dir, func(e snapshot.Entry) error {
		if internalStage(e.Path) {
			if e.Kind == snapshot.Directory {
				return fs.SkipDir
			}
			return nil
		}
		switch e.Kind {
		case snapshot.File, snapshot.Directory:
			return visit(e)
		default:
			a.problem(1, "KET_PATH_UNSAFE", e.Path, fmt.Errorf("managed path has type %s", e.Kind))
			return nil
		}
	})
	if err != nil && err != fs.SkipAll {
		a.readProblem(dir, err)
	}
}

func internalStage(name string) bool {
	base := path.Base(name)
	return strings.HasPrefix(base, ".ket-stage-")
}
