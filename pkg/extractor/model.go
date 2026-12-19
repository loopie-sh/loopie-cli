package extractor

type InteractiveElement struct {
	Tag               string `json:"tag"`
	ID                string `json:"id"`
	Label             string `json:"label,omitempty"`
	Text              string `json:"text"`
	RoleType          string `json:"role_type"`
	IsCustomComponent bool   `json:"is_custom_component"`
	SourceLoc         string `json:"source_loc"`
	ActionHint        string `json:"action_hint,omitempty"`
	ClickHandler      string `json:"click_handler,omitempty"`
	VModel            string `json:"v_model,omitempty"`
	Placeholder       string `json:"placeholder,omitempty"`
	Section           string `json:"section,omitempty"`
	CardTitle         string `json:"card_title,omitempty"`
}

type PageSkeleton struct {
	ToolMeta     map[string]string    `json:"tool_meta"`
	Headings     []string             `json:"headings"`
	CardTitles   []string             `json:"card_titles"`
	FormLabels   []string             `json:"form_labels"`
	Placeholders []string             `json:"placeholders"`
	RawButtons   []InteractiveElement `json:"raw_buttons"`
}
