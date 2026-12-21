package core

import (
	"strings"

	"github.com/lebmatter/invigil/models"
)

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
	t := c.track("partner", "create_partner", "")
	if _, err := c.q.InsertPartner.Exec(name, in.Logo, active, strings.TrimSpace(in.Description)); err != nil {
		if isUniqueViolation(err) {
			return nil, Conflict("A partner named %s already exists", name)
		}
		return nil, err
	}
	t.setID(name)
	t.done(nil)
	return c.GetPartner(name)
}

// UpdatePartner changes a partner's details.
func (c *Core) UpdatePartner(id string, in PartnerInput) (r0 *models.Partner, err error) {
	t := c.track("partner", "save_partner", id)
	defer func() { t.done(err) }()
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
func (c *Core) DeletePartner(id string) (err error) {
	t := c.track("partner", "delete_partner", id)
	defer func() { t.done(err) }()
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
func (c *Core) AddPartnerUser(partnerID string, userID int64) (err error) {
	t := c.track("partner", "add_partner_user", partnerID)
	t.open()
	t.set("user", userID)
	defer func() { t.done(err) }()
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
func (c *Core) RemovePartnerUser(partnerID string, userID int64) (err error) {
	t := c.track("partner", "remove_partner_user", partnerID)
	t.open()
	t.set("user", userID)
	defer func() { t.done(err) }()
	if err := execOne(c.q.RemovePartnerUser, "Partner member", partnerID, userID); err != nil {
		return err
	}
	_, err = c.q.RemoveUserRole.Exec(userID, models.RolePartner)
	return err
}
