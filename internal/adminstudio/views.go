package adminstudio

// Views is presentation metadata: the saved filter tabs of a collection's
// list and an optional Kanban board. It changes no API behaviour; the admin
// turns a tab into a list query and a Kanban column into a state step.
type Views struct {
	Tabs     []ViewTab     `json:"tabs,omitempty"`
	Kanban   *KanbanView   `json:"kanban,omitempty"`
	Calendar *CalendarView `json:"calendar,omitempty"`
}

// CalendarView declares a resource/time calendar projection on a collection.
type CalendarView struct {
	ID             string            `json:"id,omitempty"`
	Label          string            `json:"label,omitempty"`
	Labels         map[string]string `json:"labels,omitempty"`
	StartsAt       string            `json:"starts_at"`
	EndsAt         string            `json:"ends_at"`
	ResourceField  string            `json:"resource_field,omitempty"`
	TitleField     string            `json:"title_field,omitempty"`
	ReleasedStates []string          `json:"released_states,omitempty"`
}

// ViewTab is one saved list filter. Filter is the raw query-string fragment
// the admin sends to the list endpoint; ResolvedFilter is the same fragment
// with the caller's macros expanded and is only present when the request had
// a signed-in subject (see contenttypes.ResolveViewFilter).
type ViewTab struct {
	ID             string            `json:"id"`
	Label          string            `json:"label"`
	Labels         map[string]string `json:"labels,omitempty"`
	Filter         string            `json:"filter"`
	Icon           string            `json:"icon,omitempty"`
	ResolvedFilter string            `json:"resolved_filter,omitempty"`
}

// KanbanView groups a collection's records by one select (or state) field.
// TitleField is the card heading, CardFields the extra values on the card and
// Columns the order of the board; an empty Columns shows the field's options.
type KanbanView struct {
	ID         string            `json:"id"`
	Label      string            `json:"label"`
	Labels     map[string]string `json:"labels,omitempty"`
	Field      string            `json:"field"`
	TitleField string            `json:"title_field,omitempty"`
	CardFields []string          `json:"card_fields,omitempty"`
	Columns    []string          `json:"columns,omitempty"`
}
