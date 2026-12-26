package pocketalert

// Level is the delivery level of a message.
type Level string

// Delivery levels. LevelCritical bypasses Do Not Disturb and is a paid
// feature; free plans get LevelHigh instead.
const (
	LevelSilent   Level = "silent"
	LevelLow      Level = "low"
	LevelDefault  Level = "default"
	LevelHigh     Level = "high"
	LevelCritical Level = "critical"
)

// Priorities are the resolved levels reported in responses (Priority fields)
// and accepted by DefaultLevel params.
const (
	PrioritySilent   = -2
	PriorityLow      = -1
	PriorityDefault  = 0
	PriorityHigh     = 1
	PriorityCritical = 2
)

// ActionType is the kind of a notification action button.
type ActionType string

// Action types.
const (
	// ActionView opens Value, an http(s) URL.
	ActionView ActionType = "view"
	// ActionHTTP fires a background request described by Value, a JSON
	// string {"url": ..., "method": ..., "headers": {...}, "body": ...}.
	ActionHTTP ActionType = "http"
	// ActionCopy copies Value to the clipboard.
	ActionCopy ActionType = "copy"
)

// Action is a notification action button. A message carries at most 3.
type Action struct {
	Type  ActionType `json:"type"`
	Label string     `json:"label"`
	Value string     `json:"value"`
}

// Attachment is an image attached to a message.
type Attachment struct {
	TID         string `json:"tid"`
	FileName    string `json:"file_name"`
	ContentType string `json:"content_type"`
	FileSize    int64  `json:"file_size"`
	// Link is the download URL; it is set when reading messages.
	Link string `json:"link,omitempty"`
}

// SortOrder orders list results by creation.
type SortOrder string

// Sort orders.
const (
	SortAsc  SortOrder = "asc"
	SortDesc SortOrder = "desc"
)
