package team

import "time"

type CreateRequest struct {
	Name string `json:"name" binding:"required"`
}

// TeamDuplicateRequest names the copy; empty picks a free "<name> copy".
type TeamDuplicateRequest struct {
	Name string `json:"name,omitempty" example:"Research copy"`
}

type UpdateRequest struct {
	Name string `json:"name" binding:"required"`
}

type TeamInfo struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	Enabled   bool      `json:"enabled"`
	IsDefault bool      `json:"is_default"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// Permissions is the team account's granted capability set. Empty means
	// none; unknown future keys are returned verbatim.
	Permissions []string `json:"permissions"`
}

type ListResponse struct {
	Teams []TeamInfo `json:"teams"`
}
