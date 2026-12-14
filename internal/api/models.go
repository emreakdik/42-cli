// Package api provides a rate-limited, cached client for the 42 Intra v2 API.
package api

import (
	"fmt"
	"strings"
	"time"
)

// User represents a 42 user returned by /v2/me or /v2/users/:id.
type User struct {
	ID              int           `json:"id"`
	Email           string        `json:"email"`
	Login           string        `json:"login"`
	FirstName       string        `json:"first_name"`
	LastName        string        `json:"last_name"`
	UsualFullName   string        `json:"usual_full_name"`
	DisplayName     string        `json:"displayname"`
	Kind            string        `json:"kind"`
	Image           UserImage     `json:"image"`
	Staff           bool          `json:"staff?"`
	CorrectionPoint int           `json:"correction_point"`
	PoolMonth       string        `json:"pool_month"`
	PoolYear        string        `json:"pool_year"`
	Location        *string       `json:"location"`
	Wallet          int           `json:"wallet"`
	Alumni          bool          `json:"alumni?"`
	Active          bool          `json:"active?"`
	CursusUsers     []CursusUser  `json:"cursus_users"`
	ProjectsUsers   []ProjectUser `json:"projects_users"`
	Campus          []Campus      `json:"campus"`
	Titles          []Title       `json:"titles"`
	Achievements    []Achievement `json:"achievements"`
}

// UserImage holds profile photo links.
type UserImage struct {
	Link string `json:"link"`
}

// CursusUser holds a user's progress and skills within a cursus.
type CursusUser struct {
	ID           int        `json:"id"`
	Grade        *string    `json:"grade"`
	Level        float64    `json:"level"`
	Skills       []Skill    `json:"skills"`
	Blackholed   *time.Time `json:"blackholed_at"`
	BeginAt      *time.Time `json:"begin_at"`
	EndAt        *time.Time `json:"end_at"`
	CursusID     int        `json:"cursus_id"`
	HasCoalition bool       `json:"has_coalition"`
	Cursus       Cursus     `json:"cursus"`
}

// Cursus describes a 42 curriculum (e.g., 42cursus, C Piscine).
type Cursus struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// Skill describes a student's skill score in a cursus.
type Skill struct {
	ID    int     `json:"id"`
	Name  string  `json:"name"`
	Level float64 `json:"level"`
}

// ProjectUser summarizes a user's registration and status on a project.
type ProjectUser struct {
	ID            int        `json:"id"`
	Occurrence    int        `json:"occurrence"`
	FinalMark     *int       `json:"final_mark"`
	Status        string     `json:"status"`
	Validated     *bool      `json:"validated?"`
	CurrentTeamID *int       `json:"current_team_id"`
	Project       ProjectRef `json:"project"`
	CursusIDs     []int      `json:"cursus_ids"`
	MarkedAt      *time.Time `json:"marked_at"`
	Marked        bool       `json:"marked"`
	RetriableAt   *time.Time `json:"retriable_at"`
}

// ProjectRef holds summary project identifiers embedded in ProjectUser.
type ProjectRef struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	ParentID *int   `json:"parent_id"`
}

// Campus describes a 42 campus location.
type Campus struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	TimeZone string `json:"time_zone"`
	Country  string `json:"country"`
	City     string `json:"city"`
}

// Title describes an Intra forum/profile title.
type Title struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// Achievement describes an earned 42 achievement.
type Achievement struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Tier        string `json:"tier"`
}

// Coalition describes a user's 42 coalition.
type Coalition struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	Color    string `json:"color"`
	Score    int    `json:"score"`
	ImageURL string `json:"image_url"`
}

// APIError represents a non-2xx HTTP response returned by the 42 API.
type APIError struct {
	StatusCode      int
	Message         string
	WWWAuthenticate string
	MissingScopes   []string
}

// Error implements the error interface.
func (e *APIError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "42 API error (HTTP %d)", e.StatusCode)
	if e.Message != "" {
		fmt.Fprintf(&b, ": %s", e.Message)
	}
	if len(e.MissingScopes) > 0 {
		fmt.Fprintf(&b, " [missing scopes: %s]", strings.Join(e.MissingScopes, ", "))
	}
	return b.String()
}
