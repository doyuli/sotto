package bubble

import (
	"crypto/rand"

	"sotto/internal/config"
	"sotto/internal/translate"
)

// BubbleState initializes source content for a new session or completes OCR
// before translation starts. Results live only in the native view, not here.
type BubbleState struct {
	MaxHeight  float64         `json:"maxHeight"`
	ShowID     int64           `json:"showID"`
	ID         int64           `json:"id"`
	ReqID      string          `json:"reqID"`
	Generation int64           `json:"generation"`
	SessionID  string          `json:"sessionID"`
	Revision   int64           `json:"revision"`
	Phase      string          `json:"phase"`
	Message    string          `json:"message"`
	Trigger    string          `json:"trigger"`
	Text       string          `json:"text"`
	SourceLang string          `json:"sourceLang"`
	TargetLang string          `json:"targetLang"`
	CanReplace bool            `json:"canReplace"`
	Pinned     bool            `json:"pinned"`
	Settings   config.Settings `json:"settings"`
}

// TranslationUpdateMsg carries cumulative text for one service and request.
// Streaming is true until completion; Err settles a failure without losing text.
type TranslationUpdateMsg struct {
	Mode             config.PromptMode          `json:"mode,omitempty"`
	Dictionary       *translate.DictionaryEntry `json:"dictionary,omitempty"`
	MDict            *translate.MDictResult     `json:"mdict,omitempty"`
	DeniedOrigin     string                     `json:"-"`
	SkippedDirection bool                       `json:"skippedDirection,omitempty"`
	Streaming        bool                       `json:"streaming"`
	ReqID            string                     `json:"reqID"`
	Service          string                     `json:"service"`
	Text             string                     `json:"text"`
	DetectedLang     string                     `json:"detectedLang"`
	Err              string                     `json:"err"`
}

// RunMetaMsg tells the page the languages a request resolved to, so its
// badge and selectors can follow the automatic detection, and the
// services that will answer it. An input error ends a full run before
// any services are chosen.
type RunMetaMsg struct {
	ReqID      string   `json:"reqID"`
	SourceLang string   `json:"sourceLang"`
	TargetLang string   `json:"targetLang"`
	Services   []string `json:"services"`
	Skipped    []string `json:"skipped,omitempty"` // unsupported automatic directions
	Manual     []string `json:"manual,omitempty"`  // visible cards without a worker
	InputError string   `json:"inputError,omitempty"`
}

type BubblePresentedMsg struct {
	SessionID string `json:"sessionID"`
	ShowID    int64  `json:"showID"`
	Revision  int64  `json:"revision"`
	Focus     bool   `json:"focus"`
}

type RunStoppedMsg struct {
	ShowID    int64  `json:"showID"`
	SessionID string `json:"sessionID"`
	Revision  int64  `json:"revision"`
}

// RunReq is what a page sends to start a translation.
type RunReq struct {
	RetryOrigin string `json:"-"`
	ReqID       string `json:"reqID"`
	SessionID   string `json:"sessionID"`
	Revision    int64  `json:"revision"`
	Service     string `json:"service"`
	Text        string `json:"text"`
	SourceLang  string `json:"sourceLang"` // "" or "auto" detects
	TargetLang  string `json:"targetLang"` // "" uses the default
}

// NewRequestID identifies one translation run or presentation.
func NewRequestID() string { return rand.Text() }
