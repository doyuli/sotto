// Package design holds visual constants shared by native views and dictionary pages.
package design

import "time"

// These colors can be used in CSS and MyGo window options or parsed with ui.Hex.
const (
	AppPanelLight = "#ffffff"
	AppPanelDark  = "#222325"
	AppTextLight  = "#202020"
	AppTextDark   = "#f3f4f5"

	ControlDark = "#2c2d2f"
	PillDark    = "#3a3b3d"
	BorderLight = "#e2e5ea"
	BorderDark  = "#2e3035"
	MutedDark   = "#a0a3a7"

	AccentLight     = "#2f7fe8"
	AccentDark      = "#7db4ff"
	AccentTextLight = "#1a5fae"
	AccentTextDark  = AccentDark
	OnAccentLight   = "#ffffff"
	OnAccentDark    = "#0d1b2b"
	SelectionLight  = "#1f6fd0"
	SelectionDark   = AccentDark

	SelectionOpacityLight = 0.18
	SelectionOpacityDark  = 0.28

	SuccessLight = "#15803d"
	SuccessDark  = "#4ade80"
	ErrorLight   = "#c62828"
	ErrorDark    = "#ff8a8a"

	ScrollbarLight = "#c9c9c9"
	ScrollbarDark  = "#4a4c50"

	AppPanelBackground = "light-dark(" + AppPanelLight + ", " + AppPanelDark + ")"
)

const (
	BubblePanelLight = "#ffffff"
	BubblePanelDark  = "#202124"
	BubbleCardLight  = "#f5f6f8"
	BubbleCardDark   = "#2a2b2f"

	BubblePanelBackground = "light-dark(" + BubblePanelLight + ", " + BubblePanelDark + ")"

	MDictPreviewLight      = "#ffffff"
	MDictPreviewDark       = BubbleCardDark
	MDictPreviewBackground = "light-dark(" + MDictPreviewLight + ", " + MDictPreviewDark + ")"
)

const (
	BubbleRadius             = 12
	BubbleCardRadius         = 10
	CardRadius               = 12
	IconButtonRadius         = 6
	IconButtonSize           = 24
	ActionIconSize           = 14
	ScrollbarWidth           = 6
	ScrollbarDelay           = 900 * time.Millisecond
	StateTransition          = 150 * time.Millisecond
	BubbleComposerLineHeight = 1.5
	BubbleResultLineHeight   = 1.65
)

const (
	SnipVeil        = "#10141c1a"
	SnipBorder      = "#4cc2ff"
	SnipFill        = SnipBorder + "26"
	SnipLabelText   = "#ffffff"
	SnipLabelSize   = 11
	SnipLabelRadius = 4
	SnipBorderWidth = 1
)
