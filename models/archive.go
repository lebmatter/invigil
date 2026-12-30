package models

import "time"

// Archive is whether a record is archived. A record's own flag is
// ArchivedAt (archived_at), but a schedule or submission of an archived
// exam, a submission of an archived schedule and a question of an archived
// category count as archived through their parent. A query that reads the
// record works that out into Archived, ArchivedVia and ArchivedOn; one that
// does not leaves them zero.
type Archive struct {
	// ArchivedAt is when the record itself was archived; nil when it was not.
	ArchivedAt *time.Time `db:"archived_at" json:"-"`
	ArchivedBy *int64     `db:"archived_by" json:"-"`
	// Archived is true when the record or a parent is archived.
	Archived bool `db:"archived" json:"archived"`
	// ArchivedVia names the parent it is archived through: "" for its own
	// flag (or none), "exam", "schedule" or "category".
	ArchivedVia string `db:"archived_via" json:"archived_via,omitempty"`
	// ArchivedOn is when it was archived, its own or its parent's.
	ArchivedOn *time.Time `db:"archived_on" json:"archived_on,omitempty"`
}
