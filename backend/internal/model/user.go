package model

const (
	RoleAdmin = "admin"
	RoleUser  = "user"

	RequestStatusPending  = "pending"
	RequestStatusApproved = "approved"
	RequestStatusRejected = "rejected"
)

type User struct {
	ID          int64  `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Role        string `json:"role"`
	BottleCount int    `json:"bottle_count,omitempty"`
	RefCount    int    `json:"ref_count,omitempty"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

func (u User) IsAdmin() bool {
	return u.Role == RoleAdmin
}

type AccountRequest struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	DesiredUsername string `json:"desired_username"`
	Message         string `json:"message"`
	Status          string `json:"status"`
	WebhookSent     bool   `json:"webhook_sent"`
	CreatedAt       string `json:"created_at"`
}
