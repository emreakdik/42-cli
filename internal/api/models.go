// Package api provides a rate-limited, cached client for the 42 Intra v2 API.
package api

import (
	"encoding/json"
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
	Link     string            `json:"link"`
	Versions UserImageVersions `json:"versions"`
}

// UserImageVersions holds resized avatar variants returned by 42 Intra.
type UserImageVersions struct {
	Large  string `json:"large"`
	Medium string `json:"medium"`
	Small  string `json:"small"`
	Micro  string `json:"micro"`
}

// PreferredAvatarURL returns the best small/medium avatar URL available.
func (u UserImage) PreferredAvatarURL() string {
	for _, candidate := range []string{u.Versions.Small, u.Versions.Medium, u.Link, u.Versions.Micro} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}
	return ""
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

// ScaleTeam describes a peer evaluation session from /v2/me/scale_teams.
// Note that Corrector and Correcteds may be the JSON string "invisible"
// before the evaluation reveal window.
type ScaleTeam struct {
	ID         int             `json:"id"`
	ScaleID    int             `json:"scale_id"`
	BeginAt    time.Time       `json:"begin_at"`
	FilledAt   *time.Time      `json:"filled_at"`
	FinalMark  *int            `json:"final_mark"`
	Comment    *string         `json:"comment"`
	Corrector  json.RawMessage `json:"corrector"`
	Correcteds json.RawMessage `json:"correcteds"`
	Scale      *ScaleSummary   `json:"scale"`
	Team       *ScaleTeamTeam  `json:"team"`
	Flag       *ScaleFlag      `json:"flag"`
}

// ScaleFlag describes the evaluation outcome flag (e.g., Ok, Outstanding project).
type ScaleFlag struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Positive bool   `json:"positive"`
}

// ScaleSummary holds summary metadata about an evaluation scale.
type ScaleSummary struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Duration int    `json:"duration"`
}

// ScaleTeamTeam holds team details embedded in a ScaleTeam.
type ScaleTeamTeam struct {
	ID                int        `json:"id"`
	Name              string     `json:"name"`
	ProjectID         int        `json:"project_id"`
	RepoURL           string     `json:"repo_url"`
	ProjectGitlabPath string     `json:"project_gitlab_path"`
	Users             []TeamUser `json:"users"`
}

// TeamUser identifies a student member of a project team.
type TeamUser struct {
	ID     int    `json:"id"`
	Login  string `json:"login"`
	Leader bool   `json:"leader"`
}

// CorrectorLogin returns the evaluator login, "invisible" if unrevealed, or "".
func (s ScaleTeam) CorrectorLogin() string {
	if len(s.Corrector) == 0 {
		return ""
	}
	var str string
	if err := json.Unmarshal(s.Corrector, &str); err == nil {
		return str
	}
	var obj struct {
		Login string `json:"login"`
	}
	if err := json.Unmarshal(s.Corrector, &obj); err == nil {
		return obj.Login
	}
	return ""
}

// CorrectedLogins returns the evaluated student logins, or ["invisible"] if unrevealed.
func (s ScaleTeam) CorrectedLogins() []string {
	if len(s.Correcteds) == 0 {
		return nil
	}
	var str string
	if err := json.Unmarshal(s.Correcteds, &str); err == nil && str != "" {
		return []string{str}
	}
	var objs []struct {
		Login string `json:"login"`
	}
	if err := json.Unmarshal(s.Correcteds, &objs); err == nil {
		logins := make([]string, 0, len(objs))
		for _, o := range objs {
			if o.Login != "" {
				logins = append(logins, o.Login)
			}
		}
		return logins
	}
	return nil
}

// DisplayTitle returns the best human-readable title for the evaluation.
func (s ScaleTeam) DisplayTitle() string {
	if s.Scale != nil && strings.TrimSpace(s.Scale.Name) != "" {
		return s.Scale.Name
	}
	if s.Team != nil && strings.TrimSpace(s.Team.Name) != "" {
		return s.Team.Name
	}
	return fmt.Sprintf("Evaluation #%d", s.ID)
}

// Project describes a 42 project returned by /v2/projects/:id or list endpoints.
type Project struct {
	ID              int              `json:"id"`
	Name            string           `json:"name"`
	Slug            string           `json:"slug"`
	Difficulty      int              `json:"difficulty"`
	Exam            bool             `json:"exam"`
	Parent          *ProjectRef      `json:"parent"`
	Children        []ProjectRef     `json:"children"`
	Attachments     []Attachment     `json:"attachments"`
	ProjectSessions []ProjectSession `json:"project_sessions"`
	Cursus          []Cursus         `json:"cursus"`
	Campus          []Campus         `json:"campus"`
}

// ProjectSession describes campus/cursus-specific configuration for a project.
type ProjectSession struct {
	ID              int            `json:"id"`
	Solo            bool           `json:"solo"`
	Difficulty      int            `json:"difficulty"`
	EstimateTime    string         `json:"estimate_time"`
	DurationDays    *int           `json:"duration_days"`
	MaxPeople       *int           `json:"max_people"`
	IsSubscriptable bool           `json:"is_subscriptable"`
	Description     string         `json:"description"`
	Objectives      []string       `json:"objectives"`
	CampusID        *int           `json:"campus_id"`
	CursusID        *int           `json:"cursus_id"`
	TeamBehaviour   string         `json:"team_behaviour"`
	Scales          []ScaleSummary `json:"scales"`
}

// Attachment describes a linked PDF, video, or resource attached to a project.
type Attachment struct {
	ID        int                   `json:"id"`
	Name      string                `json:"name"`
	Slug      string                `json:"slug"`
	Type      string                `json:"type"`
	URL       string                `json:"url"`
	ThumbURL  string                `json:"thumb_url"`
	PageCount int                   `json:"page_count"`
	Language  *AttachmentLanguage   `json:"language"`
	PDF       *AttachmentPDFWrapper `json:"pdf"`
}

// DownloadURL returns the direct PDF/file URL if present.
func (a Attachment) DownloadURL() string {
	if strings.TrimSpace(a.URL) != "" {
		return strings.TrimSpace(a.URL)
	}
	if a.PDF != nil && strings.TrimSpace(a.PDF.PDF.URL) != "" {
		return strings.TrimSpace(a.PDF.PDF.URL)
	}
	return ""
}

// AttachmentPDFWrapper holds nested CarrierWave-style PDF URL fields.
type AttachmentPDFWrapper struct {
	PDF struct {
		URL string `json:"url"`
	} `json:"pdf"`
}

// AttachmentLanguage describes the language of an attachment.
type AttachmentLanguage struct {
	ID         int    `json:"id"`
	Name       string `json:"name"`
	Identifier string `json:"identifier"`
}

// Team represents a student or group team on a project, including its Vogsphere repo URL.
type Team struct {
	ID                int        `json:"id"`
	Name              string     `json:"name"`
	URL               string     `json:"url"`
	FinalMark         *int       `json:"final_mark"`
	ProjectID         int        `json:"project_id"`
	Status            string     `json:"status"`
	Users             []TeamUser `json:"users"`
	Locked            bool       `json:"locked?"`
	Validated         *bool      `json:"validated?"`
	Closed            bool       `json:"closed?"`
	RepoURL           string     `json:"repo_url"`
	RepoUUID          string     `json:"repo_uuid"`
	ProjectGitlabPath string     `json:"project_gitlab_path"`
	ProjectSessionID  int        `json:"project_session_id"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

// QuestUser describes a user's progress on a 42 quest (such as Common Core Ranks).
type QuestUser struct {
	ID          int        `json:"id"`
	EndAt       *time.Time `json:"end_at"`
	ValidatedAt *time.Time `json:"validated_at"`
	Quest       Quest      `json:"quest"`
}

// Quest describes a milestone quest in a cursus.
type Quest struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Slug     string `json:"slug"`
	Kind     string `json:"kind"`
	CursusID int    `json:"cursus_id"`
}

// ProjectData holds Holy Graph coordinates for a project session.
type ProjectData struct {
	ID               int       `json:"id"`
	Coordinates      []float64 `json:"coordinates"`
	Kind             string    `json:"kind"`
	ProjectSessionID int       `json:"project_session_id"`
}

// Slot represents a 15-minute evaluation availability slot from /v2/me/slots or /v2/projects/:id/slots.
type Slot struct {
	ID        int             `json:"id"`
	BeginAt   time.Time       `json:"begin_at"`
	EndAt     time.Time       `json:"end_at"`
	ScaleTeam json.RawMessage `json:"scale_team"`
	User      json.RawMessage `json:"user"`
}

// IsBooked reports whether this slot is reserved for an evaluation.
func (s Slot) IsBooked() bool {
	trimmed := strings.TrimSpace(string(s.ScaleTeam))
	return trimmed != "" && trimmed != "null"
}

// IsInvisibleBooking reports whether the booked scale_team is hidden as "invisible".
func (s Slot) IsInvisibleBooking() bool {
	var str string
	return json.Unmarshal(s.ScaleTeam, &str) == nil && str == "invisible"
}

// ScaleTeamID returns the booked scale_team ID if present as an object, or 0.
func (s Slot) ScaleTeamID() int {
	var obj struct {
		ID int `json:"id"`
	}
	if err := json.Unmarshal(s.ScaleTeam, &obj); err == nil {
		return obj.ID
	}
	return 0
}

// UserLogin returns the slot owner's login, "invisible", or "".
func (s Slot) UserLogin() string {
	if len(s.User) == 0 {
		return ""
	}
	var str string
	if err := json.Unmarshal(s.User, &str); err == nil {
		return str
	}
	var obj struct {
		Login string `json:"login"`
	}
	if err := json.Unmarshal(s.User, &obj); err == nil {
		return obj.Login
	}
	return ""
}

// Event describes a 42 campus event returned by /v2/campus/:id/events.
type Event struct {
	ID             int       `json:"id"`
	Name           string    `json:"name"`
	Description    string    `json:"description"`
	Location       string    `json:"location"`
	Kind           string    `json:"kind"`
	MaxPeople      *int      `json:"max_people"`
	NbrSubscribers int       `json:"nbr_subscribers"`
	BeginAt        time.Time `json:"begin_at"`
	EndAt          time.Time `json:"end_at"`
	CampusIDs      []int     `json:"campus_ids"`
	CursusIDs      []int     `json:"cursus_ids"`
}

// IsFull reports whether the event has reached its maximum capacity.
func (e Event) IsFull() bool {
	return e.MaxPeople != nil && *e.MaxPeople > 0 && e.NbrSubscribers >= *e.MaxPeople
}

// EventUser links a student to an event via /v2/users/:id/events_users or /v2/events_users.
type EventUser struct {
	ID      int   `json:"id"`
	EventID int   `json:"event_id"`
	UserID  int   `json:"user_id"`
	Event   Event `json:"event"`
}

// Location represents an active or historical campus workstation session from /v2/campus/:id/locations.
type Location struct {
	ID       int          `json:"id"`
	BeginAt  time.Time    `json:"begin_at"`
	EndAt    *time.Time   `json:"end_at"`
	Primary  bool         `json:"primary"`
	Floor    *string      `json:"floor"`
	Row      *string      `json:"row"`
	Post     *string      `json:"post"`
	Host     string       `json:"host"`
	CampusID int          `json:"campus_id"`
	User     LocationUser `json:"user"`
}

// LocationUser holds summary student information embedded in a Location.
type LocationUser struct {
	ID          int       `json:"id"`
	Login       string    `json:"login"`
	DisplayName string    `json:"displayname"`
	URL         string    `json:"url"`
	Image       UserImage `json:"image"`
}

// ProjectUserEntry represents an item returned by GET /v2/projects/:id/projects_users,
// including the embedded student summary and any teams they belong to.
type ProjectUserEntry struct {
	ID            int            `json:"id"`
	Occurrence    int            `json:"occurrence"`
	FinalMark     *int           `json:"final_mark"`
	Status        string         `json:"status"`
	Validated     *bool          `json:"validated?"`
	CurrentTeamID *int           `json:"current_team_id"`
	Marked        bool           `json:"marked"`
	CursusIDs     []int          `json:"cursus_ids"`
	CreatedAt     time.Time      `json:"created_at"`
	UpdatedAt     time.Time      `json:"updated_at"`
	Project       ProjectRef     `json:"project"`
	User          ProjectUserRef `json:"user"`
	Teams         []Team         `json:"teams"`
}

// ProjectUserRef holds summary student fields embedded in /v2/projects/:id/projects_users.
type ProjectUserRef struct {
	ID          int     `json:"id"`
	Login       string  `json:"login"`
	DisplayName string  `json:"displayname"`
	Location    *string `json:"location"`
	Active      *bool   `json:"active?"`
	URL         string  `json:"url"`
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
