package core

import (
	"strings"

	"github.com/lebmatter/invigil/models"
)

// Scope says whose data a caller may see and change. Staff (admin, manager)
// see everything; a partner user sees only their partner's rows.
//
// Every list query and every ownership check in the content API goes through
// a Scope, so tenant isolation is enforced in one place.
type Scope struct {
	UserID int64
	// All is true for staff.
	All bool
	// Partner is the caller's partner id when All is false.
	Partner string
}

// ScopeFor derives the scope of a user for the content (studio) API.
// Anyone who is neither staff nor a linked partner user is refused.
func ScopeFor(u *models.User) (Scope, error) {
	if u == nil {
		return Scope{}, Forbidden("")
	}
	if u.IsStaff() {
		return Scope{UserID: u.ID, All: true}, nil
	}
	if u.HasRole(models.RolePartner) {
		if u.PartnerID == "" {
			return Scope{}, Forbidden("Your account is not linked to any exam partner")
		}
		return Scope{UserID: u.ID, Partner: u.PartnerID}, nil
	}
	return Scope{}, Forbidden("")
}

// filter returns the partner id to filter list queries by ("" for staff).
func (s Scope) filter() string {
	if s.All {
		return ""
	}
	return s.Partner
}

// owns reports whether a row owned by partner (nil = no partner) is visible
// in this scope.
func (s Scope) owns(partner *string) bool {
	if s.All {
		return true
	}
	return partner != nil && s.Partner != "" && *partner == s.Partner
}

// stamp returns the partner a new row created in this scope belongs to.
func (s Scope) stamp() *string {
	if s.All || s.Partner == "" {
		return nil
	}
	p := s.Partner
	return &p
}

// requireStaff refuses partner callers.
func (s Scope) requireStaff() error {
	if !s.All {
		return Forbidden("")
	}
	return nil
}

// PartnerInput is the editable part of a partner.
type PartnerInput struct {
	Name        string `json:"partner_name"`
	Logo        string `json:"logo"`
	IsActive    *bool  `json:"is_active"`
	Description string `json:"description"`
}

// CreatePartner adds a tenant.
func (c *Core) CreatePartner(in PartnerInput) (*models.Partner, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, Invalid("Partner name is required")
	}
	active := in.IsActive == nil || *in.IsActive
	if _, err := c.q.InsertPartner.Exec(name, in.Logo, active, strings.TrimSpace(in.Description)); err != nil {
		if isUniqueViolation(err) {
			return nil, Conflict("A partner named %s already exists", name)
		}
		return nil, err
	}
	return c.GetPartner(name)
}

// UpdatePartner changes a partner's details.
func (c *Core) UpdatePartner(id string, in PartnerInput) (*models.Partner, error) {
	active := in.IsActive == nil || *in.IsActive
	if err := execOne(c.q.UpdatePartner, "Partner", id, in.Logo, active, strings.TrimSpace(in.Description)); err != nil {
		return nil, err
	}
	return c.GetPartner(id)
}

// GetPartner returns a partner by id.
func (c *Core) GetPartner(id string) (*models.Partner, error) {
	var p models.Partner
	if err := c.q.GetPartner.Get(&p, id); err != nil {
		return nil, notFoundOr(err, "Partner")
	}
	return &p, nil
}

// QueryPartners lists partners.
func (c *Core) QueryPartners(activeOnly bool) ([]models.Partner, error) {
	out := []models.Partner{}
	err := c.q.QueryPartners.Select(&out, activeOnly)
	return out, err
}

// DeletePartner removes a partner. Its content stays, without a partner.
// Members lose the partner role.
func (c *Core) DeletePartner(id string) error {
	ids, err := c.PartnerUserIDs(id)
	if err != nil {
		return err
	}
	if err := execOne(c.q.DeletePartner, "Partner", id); err != nil {
		return err
	}
	for _, uid := range ids {
		if _, err := c.q.RemoveUserRole.Exec(uid, models.RolePartner); err != nil {
			return err
		}
	}
	return nil
}

// PartnerUserIDs returns the ids of a partner's members.
func (c *Core) PartnerUserIDs(id string) ([]int64, error) {
	ids := []int64{}
	err := c.q.GetPartnerUserIDs.Select(&ids, id)
	return ids, err
}

// AddPartnerUser makes a user a member of a partner and grants the partner
// role. A user belongs to at most one partner.
func (c *Core) AddPartnerUser(partnerID string, userID int64) error {
	if _, err := c.GetPartner(partnerID); err != nil {
		return err
	}
	if _, err := c.q.AddPartnerUser.Exec(partnerID, userID); err != nil {
		switch {
		case isUniqueViolation(err):
			return Conflict("This user already belongs to a partner")
		case isForeignKeyViolation(err):
			return NotFound("User")
		}
		return err
	}
	return c.AddUserRoles(userID, models.RolePartner)
}

// RemovePartnerUser removes a member and revokes the partner role, which
// exampro left in place.
func (c *Core) RemovePartnerUser(partnerID string, userID int64) error {
	if err := execOne(c.q.RemovePartnerUser, "Partner member", partnerID, userID); err != nil {
		return err
	}
	_, err := c.q.RemoveUserRole.Exec(userID, models.RolePartner)
	return err
}
