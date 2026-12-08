package seed

import (
	"context"

	"github.com/google/uuid"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/app"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/ids"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/property"
)

func propertyInput(kind, label string, loc uuid.UUID, scheme, value string) property.CreateInput {
	return property.CreateInput{Kind: kind, Label: label, LocalityID: loc, IdentifierCode: scheme, IdentifierValue: value}
}

// curatedFlat creates building "Sample Heights" (premises no on the building)
// and flat 4B inside it (assessee no on the flat).
func curatedFlat(ctx context.Context, a *app.App, admin *auth.Principal, ward uuid.UUID) (uuid.UUID, error) {
	var kmc uuid.UUID
	if err := a.Pool.QueryRow(ctx, `SELECT parent_id FROM registry.admin_area WHERE id = $1`, ward).Scan(&kmc); err != nil {
		return uuid.Nil, err
	}
	building := ids.New()
	if _, err := a.Pool.Exec(ctx, `
		INSERT INTO registry.property_unit (id, kind, label, address_line, locality_area_id, provenance, created_by)
		VALUES ($1, 'building', 'Tower 2, Sample Heights (fictional)', '99Z Sample Road, Kolkata', $2, 'platform_curated', $3)`,
		building, ward, admin.ActorID); err != nil {
		return uuid.Nil, err
	}
	if _, err := a.Pool.Exec(ctx, `
		INSERT INTO registry.identifier (id, scheme_code, subject_kind, scope_level, property_unit_id, scope_area_id,
		                                 value_raw, value_normalised, valid_during, created_by)
		VALUES ($1, 'kmc_premises_no', 'property_unit', 'municipality', $2, $3, '99Z Sample Road', $4, daterange('2005-01-01', NULL), $5)`,
		ids.New(), building, kmc, property.NormaliseIdentifier("99Z Sample Road"), admin.ActorID); err != nil {
		return uuid.Nil, err
	}
	in := propertyInput("flat", "Flat 4B, Tower 2, Sample Heights (fictional)", ward, "kmc_assessee_no", "110999000001")
	in.Address = "99Z Sample Road, Kolkata"
	in.ParentID = &building
	res, err := a.Properties.Create(ctx, admin, in)
	if err != nil {
		return uuid.Nil, err
	}
	_, err = a.Pool.Exec(ctx, `UPDATE registry.property_unit SET floor_no = 4, carpet_area_sqm = 106.84 WHERE id = $1`, res.ID)
	return res.ID, err
}

// curatedPlot creates a plot whose dag was renumbered by the LR survey:
// RS dag 777 until 30 Jun 2012, LR dag 9999 since.
func curatedPlot(ctx context.Context, a *app.App, admin *auth.Principal, mouza uuid.UUID) (uuid.UUID, error) {
	res, err := a.Properties.Create(ctx, admin, propertyInput("plot", "Plot, LR dag 9999, Kalpanagar (fictional)", mouza, "", ""))
	if err != nil {
		return uuid.Nil, err
	}
	var parcel uuid.UUID
	if err := a.Pool.QueryRow(ctx, `SELECT land_parcel_id FROM registry.unit_parcel WHERE property_unit_id = $1`, res.ID).Scan(&parcel); err != nil {
		return uuid.Nil, err
	}
	for _, x := range []struct{ scheme, value, from, to string }{
		{"wb_rs_dag", "777", "1990-01-01", "2012-07-01"},
		{"wb_lr_dag", "9999", "2012-07-01", ""},
	} {
		var to any
		if x.to != "" {
			to = x.to
		}
		if _, err := a.Pool.Exec(ctx, `
			INSERT INTO registry.identifier (id, scheme_code, subject_kind, scope_level, land_parcel_id, scope_area_id,
			                                 value_raw, value_normalised, valid_during, created_by)
			VALUES ($1, $2, 'land_parcel', 'mouza', $3, $4, $5, $5, daterange($6::date, $7::date), $8)`,
			ids.New(), x.scheme, parcel, mouza, x.value, x.from, to, admin.ActorID); err != nil {
			return uuid.Nil, err
		}
	}
	return res.ID, nil
}
