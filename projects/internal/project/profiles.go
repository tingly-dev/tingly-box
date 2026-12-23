package project

import (
	"context"
	"errors"
	"time"
)

// ProfileSource is the optional host capability behind Projects' profile API
// (GET /api/v1/projects/profiles…, .design/remote-hosts.md D15 in Tingly
// Box): the launch profiles a coordinator, thread or folder session can run
// with, the model tiers each offers, and where a session's next request goes
// with the quota it draws on. Every call the Projects pages make for profiles
// is then Projects API, served the same way standalone and embedded, and a
// remote host's answers come through Tingly Box's gateway like any other
// Projects route. A host without it (the standalone binary) offers no
// profiles: empty lists, no route.
type ProfileSource interface {
	LaunchProfiles(ctx context.Context) ([]LaunchProfile, error)
	// ProfileModels lists the model tiers under profile ("" is the host's
	// default routing); ErrProfileNotFound for an unknown profile.
	ProfileModels(ctx context.Context, profile string) (LaunchModels, error)
	// LaunchRoute resolves where a session asking for tier under profile
	// goes next, falling back to model (what its latest turn asked for);
	// ErrProfileNotFound for an unknown profile.
	ProfileRoute(ctx context.Context, profile, tier, model string) (LaunchRoute, error)
}

// ErrProfileNotFound: the host has no launch profile with that id.
var ErrProfileNotFound = errors.New("profile not found")

// LaunchProfile is one launch profile a host offers, by its id and name.
type LaunchProfile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// LaunchModels: Unified means every tier requests one model, so Tiers holds
// just the default and the model can only change in the host's routing.
type LaunchModels struct {
	Unified bool              `json:"unified"`
	Tiers   []LaunchModelTier `json:"tiers"`
}

// LaunchModelTier is one model a session can ask for: the alias passed as --model
// ("" for the default), the model it requests, and where the host routes it.
type LaunchModelTier struct {
	Alias         string `json:"alias"`
	Model         string `json:"model"`
	ProviderName  string `json:"provider_name,omitempty"`
	ProviderModel string `json:"provider_model,omitempty"`
}

// LaunchRoute is where a session's requests go and the quota they draw on.
type LaunchRoute struct {
	// Scenario names the host's routing the route comes from (Tingly Box:
	// "claude_code" or "claude_code:<profile id>"); empty when it says none.
	Scenario string `json:"scenario,omitempty"`
	// RequestedModel is the model the chosen tier asks for, else the model
	// given; empty if neither is known, and then nothing below is set.
	RequestedModel string        `json:"requested_model,omitempty"`
	ProviderName   string        `json:"provider_name,omitempty"`
	ProviderModel  string        `json:"provider_model,omitempty"`
	Quota          []LaunchQuota `json:"quota"`
}

// LaunchQuota is one quota window of the routed provider.
type LaunchQuota struct {
	Type    string `json:"type"`
	Balance bool   `json:"balance"`
	// Text is the value as a status line renders it: "60% left", "$12.40".
	Text         string     `json:"text"`
	UsedPercent  float64    `json:"used_percent"`
	ResetsAt     *time.Time `json:"resets_at,omitempty"`
	LimitReached bool       `json:"limit_reached"`
	// Freshness is "fresh", or why the figure is only last-known: "stale",
	// "failed" or "unauthorized". Show a non-fresh segment as last-known.
	Freshness string `json:"freshness,omitempty" example:"fresh"`
	// FetchedAt is when the figure was last read successfully.
	FetchedAt *time.Time `json:"fetched_at,omitempty"`
}
