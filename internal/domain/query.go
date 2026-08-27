package domain

import (
	"strings"

	"github.com/vance1852/urban-flood-control/internal/apperror"
)

type Page struct {
	Limit  int `json:"limit"`
	Offset int `json:"offset"`
}

func (p Page) Normalize() (Page, error) {
	if p.Limit == 0 {
		p.Limit = 50
	}
	if p.Limit < 1 || p.Limit > 200 {
		return Page{}, apperror.New(apperror.KindValidation, "page_limit_invalid", "page limit must be between 1 and 200")
	}
	if p.Offset < 0 {
		return Page{}, apperror.New(apperror.KindValidation, "page_offset_invalid", "page offset must not be negative")
	}
	return p, nil
}

type IncidentFilter struct {
	Page
	CatchmentID int64
	Statuses    []IncidentStatus
	Severities  []Severity
	Sort        string
}

func (f IncidentFilter) Normalize() (IncidentFilter, error) {
	page, err := f.Page.Normalize()
	if err != nil {
		return IncidentFilter{}, err
	}
	f.Page = page
	if f.Sort == "" {
		f.Sort = "created_desc"
	}
	switch f.Sort {
	case "created_desc", "created_asc", "severity_desc", "updated_desc":
	default:
		return IncidentFilter{}, apperror.New(apperror.KindValidation, "sort_invalid", "unsupported incident sort order")
	}
	seenStatus := map[IncidentStatus]bool{}
	for _, status := range f.Statuses {
		if seenStatus[status] {
			continue
		}
		switch status {
		case IncidentDetected, IncidentAcknowledged, IncidentResponding, IncidentResolved, IncidentClosed:
		default:
			return IncidentFilter{}, apperror.New(apperror.KindValidation, "status_filter_invalid", "unsupported incident status")
		}
		seenStatus[status] = true
	}
	seenSeverity := map[Severity]bool{}
	for _, severity := range f.Severities {
		if seenSeverity[severity] {
			continue
		}
		if severity.Rank() == 0 {
			return IncidentFilter{}, apperror.New(apperror.KindValidation, "severity_filter_invalid", "unsupported incident severity")
		}
		seenSeverity[severity] = true
	}
	return f, nil
}

func CleanSearch(value string) string {
	value = strings.TrimSpace(value)
	value = strings.Join(strings.Fields(value), " ")
	if len(value) > 100 {
		value = value[:100]
	}
	return value
}

type AuditFilter struct {
	Page
	ActorID    int64
	ObjectType string
	ObjectID   string
	Action     string
}

func (f AuditFilter) Normalize() (AuditFilter, error) {
	page, err := f.Page.Normalize()
	if err != nil {
		return AuditFilter{}, err
	}
	f.Page = page
	f.ObjectType = CleanSearch(f.ObjectType)
	f.ObjectID = CleanSearch(f.ObjectID)
	f.Action = CleanSearch(f.Action)
	return f, nil
}
