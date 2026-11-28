package agent

// pickerRow is one /model row in Claude Code's schema order, the order it
// writes settings.json back in; a map's sorted keys flipped them each write.
type pickerRow struct {
	Model       string `json:"model"`
	Label       string `json:"label"`
	Description string `json:"description"`
}
