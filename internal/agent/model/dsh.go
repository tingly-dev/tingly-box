package model

type DshModel struct {
	ID string `yaml:"id"`
}

type DshProvider struct {
	API          string     `yaml:"api"`
	APIKeyEnv    string     `yaml:"apiKeyEnv"`
	BaseURL      string     `yaml:"baseURL"`
	DefaultInput []string   `yaml:"defaultInput,omitempty"`
	Models       []DshModel `yaml:"models"`
}
