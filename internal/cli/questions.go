package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"ket/internal/snapshot"
	"ket/schemas/v1"
)

var strictDatePattern = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)

type questionAnswer struct {
	Summary    string `json:"summary"`
	AnsweredBy string `json:"answered_by"`
	AnsweredOn string `json:"answered_on"`
	Channel    string `json:"channel"`
	RecordedBy string `json:"recorded_by"`
	TraceRef   string `json:"trace_ref,omitempty"`
}

type questionWriteback struct {
	Path   string `json:"path"`
	Anchor string `json:"anchor,omitempty"`
}

type questionRecord struct {
	SchemaVersion      int                 `json:"schema_version"`
	ID                 string              `json:"question_id"`
	Document           string              `json:"document"`
	Capability         string              `json:"capability"`
	Status             string              `json:"status"`
	RaisedBy           string              `json:"raised_by"`
	RaisedOn           string              `json:"raised_on"`
	Owner              string              `json:"owner"`
	AskedTo            string              `json:"asked_to,omitempty"`
	Due                string              `json:"due,omitempty"`
	ImpactRepositories []string            `json:"impact_repositories,omitempty"`
	SourceTask         string              `json:"source_task,omitempty"`
	InterimAssumption  string              `json:"interim_assumption,omitempty"`
	Answer             *questionAnswer     `json:"answer,omitempty"`
	DroppedReason      string              `json:"dropped_reason,omitempty"`
	WrittenBackTo      []questionWriteback `json:"written_back_to,omitempty"`
	Path               string              `json:"-"`
	Metadata           string              `json:"-"`
	WritebackValid     bool                `json:"-"`
}

func parseStrictDate(value string) (time.Time, error) {
	if !strictDatePattern.MatchString(value) {
		return time.Time{}, fmt.Errorf("date %q must use YYYY-MM-DD", value)
	}
	t, err := time.Parse(time.DateOnly, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("date %q is not a valid calendar date", value)
	}
	return t, nil
}

func isManagedRuleOrADRPath(cfg configuration, name string) bool {
	if !safeDocument(name) || cfg.historical(name) {
		return false
	}
	if inside(name, cfg.Knowledge.Decisions) {
		return true
	}
	if inside(name, cfg.Knowledge.References) {
		rel := strings.TrimPrefix(name, cfg.Knowledge.References+"/")
		parts := strings.Split(rel, "/")
		if len(parts) == 2 && idPattern.MatchString(parts[0]) && ruleDocPattern.MatchString(parts[1]) {
			return true
		}
	}
	return false
}

func (v *validation) validateQuestions() {
	v.questions = map[string]questionRecord{}
	v.runCheck("questions", func() {
		dir := v.cfg.Knowledge.Questions
		if !v.present[dir] {
			return
		}
		repos := make(map[string]bool, len(v.cfg.Repositories))
		for _, r := range v.cfg.Repositories {
			repos[r.ID] = true
		}
		metaFiles := map[string]bool{}

		// Pass 1: validate every .meta.json under questions_directory.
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
			var item questionRecord
			if err := v.decode(v1.Question, data.Bytes, &item); err != nil {
				v.schemaError(1, "KET_SCHEMA_INVALID", entry.Path, err)
				return nil
			}
			item.Metadata = entry.Path
			base := strings.TrimSuffix(path.Base(entry.Path), ".meta.json")
			expectedDoc := base + ".md"
			item.Path = path.Join(path.Dir(entry.Path), item.Document)

			if item.ID != base {
				v.problem(1, "KET_QUESTION_INVALID", entry.Path,
					fmt.Errorf("question_id %q does not match filename %q", item.ID, base))
			}
			if item.Document != expectedDoc || !safeDocument(item.Path) {
				v.problem(1, "KET_LINK_BROKEN", entry.Path,
					fmt.Errorf("question document must be %q", expectedDoc))
			} else {
				v.checkFile(v.reader, item.Path, "KET_QUESTION_PAIR_MISSING")
			}

			if strings.TrimSpace(item.RaisedBy) == "" {
				v.problem(1, "KET_QUESTION_INVALID", entry.Path, errors.New("raised_by must not be blank"))
			}
			if strings.TrimSpace(item.Owner) == "" {
				v.problem(1, "KET_QUESTION_INVALID", entry.Path, errors.New("owner must not be blank"))
			}
			if item.AskedTo != "" && strings.TrimSpace(item.AskedTo) == "" {
				v.problem(1, "KET_QUESTION_INVALID", entry.Path, errors.New("asked_to must not be blank"))
			}
			if item.InterimAssumption != "" && strings.TrimSpace(item.InterimAssumption) == "" {
				v.problem(1, "KET_QUESTION_INVALID", entry.Path, errors.New("interim_assumption must not be blank"))
			}

			if _, err := parseStrictDate(item.RaisedOn); err != nil {
				v.problem(1, "KET_QUESTION_INVALID", entry.Path, fmt.Errorf("raised_on: %w", err))
			}
			if item.Due != "" {
				if _, err := parseStrictDate(item.Due); err != nil {
					v.problem(1, "KET_QUESTION_INVALID", entry.Path, fmt.Errorf("due: %w", err))
				}
			}

			for _, repoID := range item.ImpactRepositories {
				if !repos[repoID] {
					v.problem(1, "KET_REPOSITORY_UNKNOWN", entry.Path,
						fmt.Errorf("unknown repository %q in impact_repositories", repoID))
				}
			}

			if !ruleHasCapability(v.cfg, item.Capability) {
				v.review("KET_CAPABILITY_UNDECLARED", entry.Path,
					fmt.Sprintf("question %q references undeclared capability %q", item.ID, item.Capability))
			}

			if item.SourceTask != "" {
				taskMeta := path.Join(v.cfg.Knowledge.Tasks, item.SourceTask, taskMetadata)
				st, err := v.reader.Stat(v, taskMeta)
				switch {
				case errors.Is(err, fs.ErrNotExist):
					v.review("KET_QUESTION_SOURCE_TASK_MISSING", entry.Path,
						fmt.Sprintf("source_task %q does not exist", item.SourceTask))
				case err != nil:
					v.readProblem(taskMeta, err)
				case st.Kind != snapshot.File:
					v.review("KET_QUESTION_SOURCE_TASK_MISSING", entry.Path,
						fmt.Sprintf("source_task %q has no valid task metadata", item.SourceTask))
				}
			}

			switch item.Status {
			case "open":
				if item.Answer != nil {
					v.problem(1, "KET_QUESTION_INVALID", entry.Path, errors.New("open question must omit answer"))
				}
			case "dropped":
				if strings.TrimSpace(item.DroppedReason) == "" {
					v.problem(1, "KET_QUESTION_INVALID", entry.Path, errors.New("dropped question requires non-blank dropped_reason"))
				}
			case "answered":
				if item.Answer == nil {
					v.problem(1, "KET_QUESTION_INVALID", entry.Path, errors.New("answered question requires answer"))
				} else {
					if strings.TrimSpace(item.Answer.Summary) == "" ||
						strings.TrimSpace(item.Answer.AnsweredBy) == "" ||
						strings.TrimSpace(item.Answer.RecordedBy) == "" {
						v.problem(1, "KET_QUESTION_INVALID", entry.Path,
							errors.New("answer summary, answered_by, and recorded_by must not be blank"))
					}
					if _, err := parseStrictDate(item.Answer.AnsweredOn); err != nil {
						v.problem(1, "KET_QUESTION_INVALID", entry.Path, fmt.Errorf("answer.answered_on: %w", err))
					}
					if strings.TrimSpace(item.Answer.TraceRef) == "" {
						v.diagnose("KET_QUESTION_TRACE_MISSING", "WARNING", entry.Path,
							fmt.Sprintf("answered question %s has no trace_ref", item.ID))
					}
				}
			}

			writebackOK := true
			for i, wb := range item.WrittenBackTo {
				if wb.Anchor != "" && strings.TrimSpace(wb.Anchor) == "" {
					v.problem(1, "KET_QUESTION_INVALID", entry.Path,
						fmt.Errorf("written_back_to[%d].anchor must not be blank", i))
					writebackOK = false
				}
				if !isManagedRuleOrADRPath(v.cfg, wb.Path) {
					v.problem(1, "KET_QUESTION_WRITEBACK_INVALID", entry.Path,
						fmt.Errorf("written_back_to[%d].path %q must reference a managed capability rule or ADR Markdown file", i, wb.Path))
					writebackOK = false
					continue
				}
				targetData, err := v.reader.ReadFile(v, wb.Path)
				if err != nil {
					if errors.Is(err, fs.ErrNotExist) || pathIssue(err) {
						v.problem(1, "KET_QUESTION_WRITEBACK_INVALID", entry.Path,
							fmt.Errorf("written_back_to[%d].path %q is unreadable: %w", i, wb.Path, err))
					} else {
						v.readProblem(wb.Path, err)
					}
					writebackOK = false
					continue
				}
				if !validText(targetData.Bytes) {
					v.problem(1, "KET_QUESTION_WRITEBACK_INVALID", entry.Path,
						fmt.Errorf("written_back_to[%d].path %q is not valid UTF-8 Markdown", i, wb.Path))
					writebackOK = false
				}
			}
			item.WritebackValid = len(item.WrittenBackTo) > 0 && writebackOK

			if item.Status == "answered" && len(item.WrittenBackTo) == 0 {
				v.review("KET_QUESTION_WRITEBACK_PENDING", entry.Path,
					fmt.Sprintf("answered question %s has no written_back_to targets", item.ID))
			}

			if prev, exists := v.questions[item.ID]; exists {
				v.problem(1, "KET_QUESTION_INVALID", entry.Path,
					fmt.Errorf("duplicate question_id %q (already declared in %s)", item.ID, prev.Metadata))
			} else {
				v.questions[item.ID] = item
			}
			return nil
		})

		// Pass 2: validate every Markdown document under questions_directory and require paired metadata.
		v.walkManaged(dir, func(entry snapshot.Entry) error {
			if entry.Kind != snapshot.File || !markdownFile(entry.Path) {
				return nil
			}
			if !v.cfg.historical(entry.Path) {
				ext := path.Ext(entry.Path)
				pairMeta := entry.Path[:len(entry.Path)-len(ext)] + ".meta.json"
				if !metaFiles[pairMeta] {
					v.problem(1, "KET_QUESTION_PAIR_MISSING", entry.Path,
						fmt.Errorf("question document is missing paired metadata %q", path.Base(pairMeta)))
				}
			}
			v.document(entry.Path, "")
			return nil
		})
	})

	v.validateQuestionDueDates()
}

func (v *validation) validateQuestionDueDates() {
	if v.asOf == "" {
		v.checks = append(v.checks, check{ID: "question_due_dates", Status: "NOT_RUN"})
		return
	}
	asOfDate, err := parseStrictDate(v.asOf)
	if err != nil {
		v.checks = append(v.checks, check{ID: "question_due_dates", Status: "NOT_RUN"})
		return
	}
	v.runCheck("question_due_dates", func() {
		ids := sortedKeys(v.questions)
		slices.Sort(ids)
		for _, id := range ids {
			q := v.questions[id]
			if q.Status != "open" || q.Due == "" {
				continue
			}
			dueDate, err := parseStrictDate(q.Due)
			if err != nil {
				continue
			}
			if dueDate.Before(asOfDate) {
				v.review("KET_QUESTION_OVERDUE", q.Metadata,
					fmt.Sprintf("open question %s is overdue (due %s, as of %s)", q.ID, q.Due, v.asOf))
			}
		}
	})
}
