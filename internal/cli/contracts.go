package cli

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"strings"
	"time"

	"ket/internal/pathguard"
	"ket/internal/snapshot"
	"ket/schemas/v2"
)

type dataContract struct {
	SchemaVersion   int                   `json:"schema_version"`
	ID              string                `json:"contract_id"`
	Document        string                `json:"document"`
	Kind            string                `json:"kind"`
	Status          string                `json:"status"`
	Provenance      string                `json:"provenance"`
	Tables          []contractTable       `json:"tables"`
	OwnerRepository string                `json:"owner_repository"`
	Owners          []string              `json:"owners"`
	DeclaredWriters []contractTableAccess `json:"declared_writers"`
	DeclaredReaders []contractTableAccess `json:"declared_readers"`
	Capabilities    []string              `json:"capabilities"`
	ChangeRules     string                `json:"change_rules"`
	VerifiedAgainst []verifiedAgainst     `json:"verified_against,omitempty"`
	Path            string                `json:"-"`
	Metadata        string                `json:"-"`
}

type contractTable struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type contractTableAccess struct {
	RepositoryID string   `json:"repository_id"`
	Paths        []string `json:"paths,omitempty"`
}

type verifiedAgainst struct {
	RepositoryID string `json:"repository_id"`
	Revision     string `json:"revision"`
	VerifiedOn   string `json:"verified_on"`
}

func validContractOID(id string) bool {
	return (len(id) == 40 || len(id) == 64) && strings.Trim(id, "0123456789abcdef") == ""
}

func (v *validation) validateContracts() {
	repos := make(map[string]repository, len(v.cfg.Repositories))
	for _, r := range v.cfg.Repositories {
		repos[r.ID] = r
	}
	declaredCaps := make(map[string]bool, len(v.cfg.Capabilities))
	for _, c := range v.cfg.Capabilities {
		declaredCaps[c.ID] = true
	}

	dir := v.cfg.Knowledge.Contracts
	metaFiles := map[string]bool{}
	contractsByID := map[string]dataContract{}
	tableOwners := map[string]string{}
	documentedIDs := map[string]bool{}

	if v.present[dir] {
		// Pass 1: validate every .meta.json under contracts_directory.
		v.walkManaged(dir, func(entry snapshot.Entry) error {
			if entry.Kind != snapshot.File || v.cfg.historical(entry.Path) || !strings.HasSuffix(entry.Path, ".meta.json") {
				return nil
			}
			metaFiles[entry.Path] = true
			data, err := v.readFile(v.reader, entry.Path)
			if err != nil {
				v.readProblem(entry.Path, err)
				return nil
			}
			var item dataContract
			if err := v.decode(v2.Contract, data.Bytes, &item); err != nil {
				v.schemaError(1, "KET_SCHEMA_INVALID", entry.Path, err)
				return nil
			}
			item.Metadata = entry.Path
			base := strings.TrimSuffix(path.Base(entry.Path), ".meta.json")
			expectedDoc := base + ".md"
			item.Path = path.Join(path.Dir(entry.Path), item.Document)

			idMatches := item.ID == base
			if !idMatches {
				v.problem(1, "KET_CONTRACT_INVALID", entry.Path, fmt.Errorf("contract_id %q does not match filename %q", item.ID, base))
			}

			docMatches := item.Document == expectedDoc && safeDocument(item.Path)
			pairedExists := false
			if !docMatches {
				v.problem(1, "KET_LINK_BROKEN", entry.Path, fmt.Errorf("contract document must be %q", expectedDoc))
			} else {
				pairedExists = v.checkFile(v.reader, item.Path, "KET_LINK_BROKEN")
			}

			if prev, exists := contractsByID[item.ID]; exists {
				v.problem(1, "KET_CONTRACT_INVALID", entry.Path, fmt.Errorf("duplicate contract_id %q (already declared in %s)", item.ID, prev.Metadata))
			} else {
				contractsByID[item.ID] = item
			}

			if idMatches && docMatches && pairedExists {
				documentedIDs[item.ID] = true
			}

			if strings.TrimSpace(item.ChangeRules) == "" {
				v.problem(1, "KET_CONTRACT_INVALID", entry.Path, errors.New("change_rules must not be blank"))
			}
			for _, owner := range item.Owners {
				if strings.TrimSpace(owner) == "" {
					v.problem(1, "KET_CONTRACT_INVALID", entry.Path, errors.New("owners must not contain blank entries"))
				}
			}
			if item.Status == "recorded" {
				if len(item.Owners) == 0 {
					v.problem(1, "KET_CONTRACT_INVALID", entry.Path, errors.New("recorded contracts require at least one owner"))
				}
				if item.Provenance != "written" && item.Provenance != "oral_recorded" {
					v.problem(1, "KET_CONTRACT_INVALID", entry.Path, fmt.Errorf("recorded contracts require provenance written or oral_recorded, got %q", item.Provenance))
				}
			}
			if (item.Provenance == "code_derived" || item.Provenance == "ai_draft") && item.Status != "draft" {
				v.problem(1, "KET_CONTRACT_INVALID", entry.Path, fmt.Errorf("contracts with provenance %q must remain draft", item.Provenance))
			}

			seenTables := map[string]bool{}
			for _, tbl := range item.Tables {
				if strings.TrimSpace(tbl.Name) == "" {
					v.problem(1, "KET_CONTRACT_INVALID", entry.Path, errors.New("table name must not be blank"))
					continue
				}
				if tbl.Description != "" && strings.TrimSpace(tbl.Description) == "" {
					v.problem(1, "KET_CONTRACT_INVALID", entry.Path, fmt.Errorf("table %q description must not be blank", tbl.Name))
				}
				tblKey := strings.ToLower(tbl.Name)
				if seenTables[tblKey] {
					v.problem(1, "KET_CONTRACT_INVALID", entry.Path, fmt.Errorf("duplicate table %q in contract %q", tbl.Name, item.ID))
					continue
				}
				seenTables[tblKey] = true
				if prev, dup := tableOwners[tblKey]; dup {
					v.problem(1, "KET_CONTRACT_INVALID", entry.Path, fmt.Errorf("duplicate table %q (already declared in %s)", tbl.Name, prev))
				} else {
					tableOwners[tblKey] = entry.Path
				}
			}

			if _, ok := repos[item.OwnerRepository]; !ok {
				v.problem(1, "KET_REPOSITORY_UNKNOWN", entry.Path, fmt.Errorf("unknown owner_repository %q", item.OwnerRepository))
			}
			v.validateContractAccess(entry.Path, "declared_writers", item.DeclaredWriters, repos)
			v.validateContractAccess(entry.Path, "declared_readers", item.DeclaredReaders, repos)

			for _, va := range item.VerifiedAgainst {
				repo, ok := repos[va.RepositoryID]
				if !ok {
					v.problem(1, "KET_REPOSITORY_UNKNOWN", entry.Path, fmt.Errorf("unknown verified_against repository_id %q", va.RepositoryID))
				}
				if ok && repo.Location == "self" {
					if va.Revision != "" && v.project != nil && v.project.repo != nil && !v.project.repo.ValidOID(va.Revision) {
						v.problem(1, "KET_CONTRACT_INVALID", entry.Path, fmt.Errorf("verified_against revision %q does not match repository %q object format", va.Revision, va.RepositoryID))
					}
				} else if va.Revision == "" {
					v.problem(1, "KET_CONTRACT_INVALID", entry.Path, fmt.Errorf("verified_against revision is required for non-self repository %q", va.RepositoryID))
				} else if !validContractOID(va.Revision) {
					v.problem(1, "KET_CONTRACT_INVALID", entry.Path, fmt.Errorf("verified_against revision %q must be a full Git object ID", va.Revision))
				}
				if _, err := time.Parse(time.DateOnly, va.VerifiedOn); err != nil {
					v.problem(1, "KET_CONTRACT_INVALID", entry.Path, fmt.Errorf("verified_against verified_on %q must be a valid YYYY-MM-DD date", va.VerifiedOn))
				}
			}

			for _, capID := range item.Capabilities {
				if !declaredCaps[capID] {
					v.review("KET_CAPABILITY_UNDECLARED", entry.Path, fmt.Sprintf("contract %q references undeclared capability %q", item.ID, capID))
				}
			}
			return nil
		})

		// Pass 2: validate every Markdown document under contracts_directory and require paired metadata.
		v.walkManaged(dir, func(entry snapshot.Entry) error {
			if entry.Kind != snapshot.File || !markdownFile(entry.Path) {
				return nil
			}
			if !v.cfg.historical(entry.Path) {
				ext := path.Ext(entry.Path)
				pairMeta := entry.Path[:len(entry.Path)-len(ext)] + ".meta.json"
				if !metaFiles[pairMeta] {
					v.problem(1, "KET_CONTRACT_METADATA_MISSING", entry.Path, fmt.Errorf("contract document is missing paired metadata %q", path.Base(pairMeta)))
				}
			}
			v.document(entry.Path, "")
			return nil
		})
	}

	// Flag projects that register external repositories without declaring any data contracts.
	hasExternalRepo := false
	for _, r := range v.cfg.Repositories {
		if r.Location == "external" {
			hasExternalRepo = true
			break
		}
	}
	if hasExternalRepo && len(contractsByID) == 0 {
		v.diagnose(
			"KET_CONTRACTS_UNDECLARED",
			"WARNING",
			configFile,
			"project registers external repository/repositories but declares no data contracts; table ownership, cardinality, column precision, and soft-delete semantics are undocumented",
		)
	}

	// Flag contracts referenced by impact_rules that have no documented contract file.
	undocumented := map[string][]string{}
	for _, rule := range v.cfg.ImpactRules {
		for _, contractID := range rule.Contracts {
			if !documentedIDs[contractID] {
				undocumented[contractID] = append(undocumented[contractID], rule.ID)
			}
		}
	}
	for _, contractID := range sortedKeys(undocumented) {
		rules := undocumented[contractID]
		slices.Sort(rules)
		rules = slices.Compact(rules)
		v.review(
			"KET_CONTRACT_UNDOCUMENTED",
			configFile,
			fmt.Sprintf("impact rule(s) %s reference undocumented contract %q", strings.Join(rules, ", "), contractID),
		)
	}
}

func (v *validation) validateContractAccess(file, field string, entries []contractTableAccess, repos map[string]repository) {
	for _, acc := range entries {
		if _, ok := repos[acc.RepositoryID]; !ok {
			v.problem(1, "KET_REPOSITORY_UNKNOWN", file, fmt.Errorf("unknown %s repository_id %q", field, acc.RepositoryID))
		}
		for _, p := range acc.Paths {
			if p == "." || !pathguard.Valid(p) {
				v.problem(1, "KET_PATH_UNSAFE", file, fmt.Errorf("invalid %s path %q", field, p))
			}
		}
	}
}

// loadContracts reads all data_table contracts from a fixed snapshot reader.
// Missing contracts directory is treated as an empty set.
func (a *invocation) loadContracts(r snapshot.SnapshotReader, cfg configuration) ([]dataContract, bool) {
	dir := cfg.Knowledge.Contracts
	root, err := r.Stat(a, dir)
	if errors.Is(err, fs.ErrNotExist) {
		return []dataContract{}, true
	}
	if err != nil {
		a.readProblem(dir, err)
		return nil, false
	}
	if root.Kind != snapshot.Directory {
		a.problem(1, "KET_PATH_UNSAFE", dir, fmt.Errorf("expected contracts directory, found %s", root.Kind))
		return nil, false
	}
	contracts := []dataContract{}
	seenID := map[string]string{}
	seenTable := map[string]string{}
	ok := true
	a.walk(r, dir, func(entry snapshot.Entry) error {
		if entry.Kind != snapshot.File || cfg.historical(entry.Path) || !strings.HasSuffix(entry.Path, ".meta.json") {
			return nil
		}
		data, err := r.ReadFile(a, entry.Path)
		if err != nil {
			a.readProblem(entry.Path, err)
			ok = false
			return nil
		}
		var item dataContract
		if err := a.decode(v2.Contract, data.Bytes, &item); err != nil {
			a.schemaError(1, "KET_SCHEMA_INVALID", entry.Path, err)
			ok = false
			return nil
		}
		item.Metadata = entry.Path
		item.Path = path.Join(path.Dir(entry.Path), item.Document)
		if prev, dup := seenID[item.ID]; dup {
			a.problem(1, "KET_CONTRACT_INVALID", entry.Path, fmt.Errorf("duplicate contract_id %q (already declared in %s)", item.ID, prev))
			ok = false
			return nil
		}
		seenID[item.ID] = entry.Path
		for _, tbl := range item.Tables {
			tblKey := strings.ToLower(tbl.Name)
			if prev, dup := seenTable[tblKey]; dup {
				a.problem(1, "KET_CONTRACT_INVALID", entry.Path, fmt.Errorf("duplicate table %q (already declared in %s)", tbl.Name, prev))
				ok = false
			} else {
				seenTable[tblKey] = entry.Path
			}
		}
		contracts = append(contracts, item)
		return nil
	})
	slices.SortFunc(contracts, func(x, y dataContract) int {
		return cmp.Or(strings.Compare(x.ID, y.ID), strings.Compare(x.Metadata, y.Metadata))
	})
	return contracts, ok
}
