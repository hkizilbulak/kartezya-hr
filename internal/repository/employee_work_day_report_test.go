package repository

import (
	"strings"
	"testing"

	"kartezya-hr/internal/config"
	"kartezya-hr/internal/domain"
)

func TestBuildWorkDayReportQuery_IsActiveFilter(t *testing.T) {
	cfg := &config.Config{}
	cfg.Database.TablePrefix = "hr"
	domain.SetConfig(cfg)

	trueVal := true
	falseVal := false

	t.Run("active only", func(t *testing.T) {
		query, _ := buildWorkDayReportQuery("2026-01-01", "2026-01-31", nil, nil, &trueVal)
		if !strings.Contains(query, "AND e.leave_date IS NULL") {
			t.Fatalf("expected active filter (e.leave_date IS NULL), got:\n%s", query)
		}
		if strings.Contains(query, "AND e.leave_date IS NOT NULL") {
			t.Fatalf("did not expect inactive filter, got:\n%s", query)
		}
	})

	t.Run("former employees only", func(t *testing.T) {
		query, _ := buildWorkDayReportQuery("2026-01-01", "2026-01-31", nil, nil, &falseVal)
		if !strings.Contains(query, "AND e.leave_date IS NOT NULL") {
			t.Fatalf("expected inactive filter (e.leave_date IS NOT NULL), got:\n%s", query)
		}
		if strings.Contains(query, "AND e.leave_date IS NULL") {
			t.Fatalf("did not expect active filter, got:\n%s", query)
		}
	})

	t.Run("all employees when isActive is nil", func(t *testing.T) {
		query, _ := buildWorkDayReportQuery("2026-01-01", "2026-01-31", nil, nil, nil)
		if strings.Contains(query, "AND e.leave_date IS NULL") || strings.Contains(query, "AND e.leave_date IS NOT NULL") {
			t.Fatalf("expected no leave_date status filter when isActive is nil, got:\n%s", query)
		}
	})
}
