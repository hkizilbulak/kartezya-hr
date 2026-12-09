package handler

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"kartezya-hr/internal/types"

	"github.com/gin-gonic/gin"
)

type stubReportServiceForWorkDay struct {
	lastFilter        *types.WorkDayReportFilter
	lastExportRequest *types.WorkDayReportExportRequest
}

func (s *stubReportServiceForWorkDay) GetWorkDayReport(filter *types.WorkDayReportFilter) (*types.WorkDayReportResponse, error) {
	s.lastFilter = filter
	return &types.WorkDayReportResponse{Rows: []types.WorkDayReportRow{}}, nil
}

func (s *stubReportServiceForWorkDay) ExportWorkDayReportExcel(request *types.WorkDayReportExportRequest) ([]byte, error) {
	s.lastExportRequest = request
	return []byte("xlsx"), nil
}

func (s *stubReportServiceForWorkDay) GetEforReport(*types.WorkDayReportFilter) (*types.EforReportResponse, error) {
	return nil, nil
}

func (s *stubReportServiceForWorkDay) GetGradeReportData(*types.GradeReportFilter) (*types.GradeReportResponse, error) {
	return nil, nil
}

func (s *stubReportServiceForWorkDay) ExportGradeReportExcel(*types.GradeReportFilter) ([]byte, error) {
	return nil, nil
}

func (s *stubReportServiceForWorkDay) GetContractReportData(*types.ContractReportFilter) (*types.ContractReportResponse, error) {
	return nil, nil
}

func (s *stubReportServiceForWorkDay) ExportContractReportExcel(*types.ContractReportExportRequest) ([]byte, error) {
	return nil, nil
}

func TestGetWorkDayReport_IsActiveQueryParam(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name         string
		query        string
		wantStatus   int
		wantIsActive *bool
		expectCalled bool
	}{
		{
			name:         "active only",
			query:        "start_date=2026-01-01&end_date=2026-01-31&is_active=true",
			wantStatus:   http.StatusOK,
			wantIsActive: boolPtr(true),
			expectCalled: true,
		},
		{
			name:         "former only",
			query:        "start_date=2026-01-01&end_date=2026-01-31&is_active=false",
			wantStatus:   http.StatusOK,
			wantIsActive: boolPtr(false),
			expectCalled: true,
		},
		{
			name:         "all when omitted",
			query:        "start_date=2026-01-01&end_date=2026-01-31",
			wantStatus:   http.StatusOK,
			wantIsActive: nil,
			expectCalled: true,
		},
		{
			name:         "invalid boolean returns 400",
			query:        "start_date=2026-01-01&end_date=2026-01-31&is_active=invalid",
			wantStatus:   http.StatusBadRequest,
			wantIsActive: nil,
			expectCalled: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stub := &stubReportServiceForWorkDay{}
			h := NewReportHandler(stub, nil, nil, nil)

			router := gin.New()
			router.GET("/reports/work-day", h.GetWorkDayReport)

			req := httptest.NewRequest(http.MethodGet, "/reports/work-day?"+tc.query, nil)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tc.wantStatus, rec.Body.String())
			}

			if !tc.expectCalled {
				if stub.lastFilter != nil {
					t.Fatalf("expected service not to be called on invalid input")
				}
				return
			}

			if stub.lastFilter == nil {
				t.Fatalf("expected service to be called")
			}

			if tc.wantIsActive == nil {
				if stub.lastFilter.IsActive != nil {
					t.Fatalf("expected IsActive == nil, got %v", *stub.lastFilter.IsActive)
				}
			} else if stub.lastFilter.IsActive == nil || *stub.lastFilter.IsActive != *tc.wantIsActive {
				t.Fatalf("expected IsActive == %v, got %v", *tc.wantIsActive, stub.lastFilter.IsActive)
			}
		})
	}
}

func TestExportWorkDayReportExcel_ForwardsIsActive(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tests := []struct {
		name         string
		body         string
		wantIsActive *bool
	}{
		{
			name:         "active only",
			body:         `{"start_date":"2026-01-01","end_date":"2026-01-31","is_active":true,"export_columns":[{"key":"first_name","label":"Ad"}]}`,
			wantIsActive: boolPtr(true),
		},
		{
			name:         "former only",
			body:         `{"start_date":"2026-01-01","end_date":"2026-01-31","is_active":false,"export_columns":[{"key":"first_name","label":"Ad"}]}`,
			wantIsActive: boolPtr(false),
		},
		{
			name:         "all when omitted",
			body:         `{"start_date":"2026-01-01","end_date":"2026-01-31","export_columns":[{"key":"first_name","label":"Ad"}]}`,
			wantIsActive: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			stub := &stubReportServiceForWorkDay{}
			h := NewReportHandler(stub, nil, nil, nil)

			router := gin.New()
			router.POST("/reports/work-day/export", h.ExportWorkDayReportExcel)

			req := httptest.NewRequest(http.MethodPost, "/reports/work-day/export", bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, http.StatusOK, rec.Body.String())
			}

			if stub.lastExportRequest == nil {
				t.Fatalf("expected export service to be called")
			}

			if tc.wantIsActive == nil {
				if stub.lastExportRequest.IsActive != nil {
					t.Fatalf("expected IsActive == nil, got %v", *stub.lastExportRequest.IsActive)
				}
			} else if stub.lastExportRequest.IsActive == nil || *stub.lastExportRequest.IsActive != *tc.wantIsActive {
				t.Fatalf("expected IsActive == %v, got %v", *tc.wantIsActive, stub.lastExportRequest.IsActive)
			}
		})
	}
}

func boolPtr(v bool) *bool {
	return &v
}
