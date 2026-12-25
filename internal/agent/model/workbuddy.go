package model

type WorkBuddyModelEntry struct {
	APIKey            string `json:"apiKey"`
	ID                string `json:"id"`
	Name              string `json:"name"`
	SupportsImages    bool   `json:"supportsImages"`
	SupportsReasoning bool   `json:"supportsReasoning"`
	SupportsToolCall  bool   `json:"supportsToolCall"`
	URL               string `json:"url"`
	Vendor            string `json:"vendor"`
}
