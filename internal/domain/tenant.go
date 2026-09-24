package domain

// Tenant is the workspace identity available to authenticated admin handlers.
type Tenant struct {
	ID   string `json:"id"`
	Slug string `json:"slug"`
	Name string `json:"name"`
}
