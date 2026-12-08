package web

import (
	"context"
	"fmt"
	"html/template"
	"strings"
	"time"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
)

func contextWith(ctx context.Context, k, v any) context.Context { return context.WithValue(ctx, k, v) }

var labels = map[string]string{
	// property kinds
	"flat": "Flat", "plot": "Plot of land", "independent_house": "Independent house", "building": "Building",
	"commercial_unit": "Commercial unit",
	// submission statuses
	"draft": "Draft", "submitted": "Waiting for review", "in_review": "In review", "needs_info": "More information needed",
	"accepted": "Accepted", "rejected": "Not accepted", "withdrawn": "Withdrawn",
	// search statuses
	"open": "Open", "sourcing": "Being searched", "fulfilled": "Records found", "not_found": "Not found", "cancelled": "Cancelled",
	// retrieval methods
	"customer_upload": "Uploaded by the customer", "certified_copy": "Certified copy from the office",
	"rti": "RTI reply", "public_portal_by_customer": "Public portal, retrieved by the customer", "api": "Agreed API",
	"customer_obtained": "Obtained by the customer",
	// priorities
	"standard": "Standard", "express": "Express",
	// visibility
	"private": "Private to its holder", "catalog": "Platform record",
	// roles
	"customer_admin": "Account admin", "customer_member": "Member", "platform_admin": "Platform admin",
	"platform_reviewer": "Reviewer", "platform_sourcer": "Records team",
	// org kinds
	"law_firm": "Law firm", "individual": "Individual", "broker": "Broker", "lender": "Lender", "platform": "Platform",
	// anchor
	"submitting": "Being anchored", "confirmed": "Anchored", "simulated": "Simulated chain (development only)",
	"fabric": "Hyperledger Fabric", "none": "Off",
}

var funcs = template.FuncMap{
	"label": func(code string) string {
		if l, ok := labels[code]; ok {
			return l
		}
		return strings.ReplaceAll(code, "_", " ")
	},
	"date": func(t any) string {
		switch v := t.(type) {
		case time.Time:
			if v.IsZero() {
				return ""
			}
			return v.Format("2 Jan 2006")
		case *time.Time:
			if v == nil {
				return ""
			}
			return v.Format("2 Jan 2006")
		}
		return ""
	},
	"when": func(t any) string {
		switch v := t.(type) {
		case time.Time:
			return v.In(ist).Format("2 Jan 2006, 15:04 IST")
		case *time.Time:
			if v == nil {
				return ""
			}
			return v.In(ist).Format("2 Jan 2006, 15:04 IST")
		}
		return ""
	},
	"isodate": func(t time.Time) string { return t.Format(time.DateOnly) },
	"short": func(s string) string {
		if len(s) > 12 {
			return s[:12] + "…"
		}
		return s
	},
	"size": func(n int64) string {
		switch {
		case n >= 1<<20:
			return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
		case n >= 1<<10:
			return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
		}
		return fmt.Sprintf("%d bytes", n)
	},
	"can":   func(p *auth.Principal, perm string) bool { return p.Can(auth.Permission(perm)) },
	"staff": func(p *auth.Principal) bool { return p.IsPlatform() },
	"plural": func(n int, one, many string) string {
		if n == 1 {
			return one
		}
		return many
	},
	"flashIsError": func(s string) bool { return strings.HasPrefix(s, "⚠") },
	"flashText":    func(s string) string { return strings.TrimSpace(strings.TrimPrefix(s, "⚠")) },
	"overdue": func(due *time.Time, status string) bool {
		return due != nil && (status == "submitted" || status == "in_review" || status == "open" || status == "sourcing") && time.Now().After(*due)
	},
	"today":  func() string { return time.Now().In(ist).Format(time.DateOnly) },
	"active": func(path, prefix string) bool { return path == prefix || strings.HasPrefix(path, prefix+"/") },
}
