package v2

const Version = 2

type TaskInitRecord struct {
	SchemaVersion    int              `json:"schema_version"`
	TaskSlug         string           `json:"task_slug"`
	Title            string           `json:"title"`
	SourceType       string           `json:"source_type"`
	Source           *string          `json:"source"`
	Owner            *string          `json:"owner"`
	Status           string           `json:"status"`
	Stages           []string         `json:"stages"`
	KnowledgeBaseSHA *string          `json:"knowledge_base_sha"`
	Repositories     []TaskRepository `json:"repositories"`
}

type TaskRepository struct {
	ID string `json:"id"`
}

type LocalBindings struct {
	SchemaVersion   int               `json:"schema_version"`
	ProjectID       string            `json:"project_id"`
	KnowledgeRoot   string            `json:"knowledge_root"`
	RepositoryPaths map[string]string `json:"repository_paths"`
}

type Response struct {
	SchemaVersion int            `json:"schema_version"`
	Command       string         `json:"command"`
	Status        string         `json:"status"`
	Result        map[string]any `json:"result"`
	Diagnostics   []Diagnostic   `json:"diagnostics"`
}

type Diagnostic struct {
	Code       string         `json:"code"`
	Severity   string         `json:"severity"`
	Message    string         `json:"message"`
	File       string         `json:"file,omitempty"`
	Location   *string        `json:"location,omitempty"`
	Evidence   map[string]any `json:"evidence,omitempty"`
	Suggestion string         `json:"suggestion,omitempty"`
}
