package repository

import (
	"database/sql"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"kartezya-hr/internal/config"
	"kartezya-hr/internal/domain"
	"kartezya-hr/internal/types"

	sqlite3 "github.com/mattn/go-sqlite3"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// sqliteWithRegexpDriver is a SQLite driver that also provides PostgreSQL's
// regexp_replace(source, pattern, replacement, flags), which the name/title
// filters use. Only the 'g' (replace all) flag is needed by the repository.
const sqliteWithRegexpDriver = "sqlite3_with_regexp_replace"

var registerSQLiteWithRegexpOnce sync.Once

func registerSQLiteWithRegexp() {
	registerSQLiteWithRegexpOnce.Do(func() {
		sql.Register(sqliteWithRegexpDriver, &sqlite3.SQLiteDriver{
			ConnectHook: func(conn *sqlite3.SQLiteConn) error {
				return conn.RegisterFunc("regexp_replace", func(source, pattern, replacement, flags string) (string, error) {
					re, err := regexp.Compile(pattern)
					if err != nil {
						return "", err
					}
					if strings.Contains(flags, "g") {
						return re.ReplaceAllString(source, replacement), nil
					}
					loc := re.FindStringIndex(source)
					if loc == nil {
						return source, nil
					}
					return source[:loc[0]] + replacement + source[loc[1]:], nil
				}, true)
			},
		})
	})
}

func newCurrentWorkInfoTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	registerSQLiteWithRegexp()

	cfg := &config.Config{}
	cfg.Database.TablePrefix = "hr"
	domain.SetConfig(cfg)

	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())
	db, err := gorm.Open(sqlite.New(sqlite.Config{DriverName: sqliteWithRegexpDriver, DSN: dsn}), &gorm.Config{
		DisableForeignKeyConstraintWhenMigrating: true,
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&domain.User{},
		&domain.Role{},
		&domain.UserRole{},
		&domain.Grade{},
		&domain.Employee{},
		&domain.EmployeeGrade{},
		&domain.EmployeeWorkInformation{},
		&domain.Company{},
		&domain.Department{},
		&domain.JobPosition{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// seedCurrentWorkInfoFixture:
//   - Employee 1 was an intern in department 1 (company 1) and is now a junior developer
//     in department 2 (company 2). Only the newest work record is current.
//   - Employee 2 is currently an intern in department 1 (company 1).
//   - Employee 3 is a junior developer whose newer intern record is soft-deleted, so the
//     junior developer record is current.
func seedCurrentWorkInfoFixture(t *testing.T, db *gorm.DB) {
	t.Helper()

	mustCreate := func(v interface{}) {
		t.Helper()
		if err := db.Create(v).Error; err != nil {
			t.Fatalf("seed %T: %v", v, err)
		}
	}

	mustCreate(&domain.Company{AuditableModel: domain.AuditableModel{ID: 1}, Name: "Company One"})
	mustCreate(&domain.Company{AuditableModel: domain.AuditableModel{ID: 2}, Name: "Company Two"})
	mustCreate(&domain.Department{AuditableModel: domain.AuditableModel{ID: 1}, CompanyID: 1, Name: "Internship Pool", Manager: "Old Manager"})
	mustCreate(&domain.Department{AuditableModel: domain.AuditableModel{ID: 2}, CompanyID: 2, Name: "Software", Manager: "New Manager"})
	mustCreate(&domain.JobPosition{AuditableModel: domain.AuditableModel{ID: 1}, Title: "Intern"})
	mustCreate(&domain.JobPosition{AuditableModel: domain.AuditableModel{ID: 2}, Title: "Junior Developer"})

	for i := uint(1); i <= 3; i++ {
		mustCreate(&domain.User{AuditableModel: domain.AuditableModel{ID: i}, Email: fmt.Sprintf("cwi%d@test.com", i), Password: "x"})
		mustCreate(&domain.Employee{AuditableModel: domain.AuditableModel{ID: i}, UserID: i, FirstName: fmt.Sprintf("E%d", i), LastName: "L", Status: "ACTIVE"})
	}

	d := func(year int, month time.Month) time.Time { return time.Date(year, month, 1, 0, 0, 0, 0, time.UTC) }
	internEnd := d(2025, time.December)

	for _, wi := range []domain.EmployeeWorkInformation{
		// Employee 1: former intern, now junior developer.
		{AuditableModel: domain.AuditableModel{ID: 1}, EmployeeID: 1, CompanyID: 1, DepartmentID: 1, JobPositionID: 1, StartDate: d(2025, time.January), EndDate: &internEnd},
		{AuditableModel: domain.AuditableModel{ID: 2}, EmployeeID: 1, CompanyID: 2, DepartmentID: 2, JobPositionID: 2, StartDate: d(2026, time.January)},
		// Employee 2: current intern.
		{AuditableModel: domain.AuditableModel{ID: 3}, EmployeeID: 2, CompanyID: 1, DepartmentID: 1, JobPositionID: 1, StartDate: d(2026, time.February)},
		// Employee 3: junior developer; a newer intern record was deleted.
		{AuditableModel: domain.AuditableModel{ID: 4}, EmployeeID: 3, CompanyID: 2, DepartmentID: 2, JobPositionID: 2, StartDate: d(2026, time.January)},
		{AuditableModel: domain.AuditableModel{ID: 5, Deleted: true}, EmployeeID: 3, CompanyID: 1, DepartmentID: 1, JobPositionID: 1, StartDate: d(2026, time.March)},
	} {
		wi := wi
		mustCreate(&wi)
	}
}

func TestEmployeeFilters_UseCurrentWorkInformation(t *testing.T) {
	db := newCurrentWorkInfoTestDB(t)
	seedCurrentWorkInfoFixture(t, db)
	repo := NewEmployeeRepository(db)
	sort := types.SortParams{Sort: "id", Direction: "ASC"}

	cases := []struct {
		name    string
		filters map[string]interface{}
		want    []uint
	}{
		{"job title intern excludes former interns", map[string]interface{}{"job_title": "Intern"}, []uint{2}},
		{"job title junior developer includes promoted employee", map[string]interface{}{"job_title": "Junior Developer"}, []uint{1, 3}},
		{"company name", map[string]interface{}{"company": "Company One"}, []uint{2}},
		{"department name", map[string]interface{}{"department": "Internship"}, []uint{2}},
		{"company id", map[string]interface{}{"company_id": 2}, []uint{1, 3}},
		{"department ids", map[string]interface{}{"department_ids": []int{1}}, []uint{2}},
		{"manager", map[string]interface{}{"manager": "Old Manager"}, []uint{2}},
		{"company id + department ids", map[string]interface{}{"company_id": 1, "department_ids": []int{1}}, []uint{2}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			list, total, err := repo.GetAllWithFilters(100, 0, sort, tc.filters)
			if err != nil {
				t.Fatalf("GetAllWithFilters: %v", err)
			}
			got := employeeIDSet(list)
			if int(total) != len(tc.want) || len(list) != len(tc.want) {
				t.Fatalf("want ids %v, got total=%d ids=%v", tc.want, total, got)
			}
			for _, id := range tc.want {
				if !got[id] {
					t.Fatalf("want ids %v, got %v", tc.want, got)
				}
			}

			count, err := repo.GetTotalCountWithFilters(tc.filters)
			if err != nil {
				t.Fatalf("GetTotalCountWithFilters: %v", err)
			}
			if count != total {
				t.Fatalf("list total %d != GetTotalCountWithFilters %d", total, count)
			}
		})
	}
}

func TestCurrentWorkInformationCondition_UsesLatestNonDeletedRow(t *testing.T) {
	cfg := &config.Config{}
	cfg.Database.TablePrefix = "hr"
	domain.SetConfig(cfg)

	cond := currentWorkInformationCondition("wi")
	for _, part := range []string{
		"wi.id = (",
		"FROM " + domain.GetTableName("hr_employee_work_information") + " cwi",
		"cwi.employee_id = wi.employee_id",
		"cwi.deleted = false",
		"ORDER BY cwi.start_date DESC, cwi.id DESC",
		"LIMIT 1",
	} {
		if !strings.Contains(cond, part) {
			t.Fatalf("condition missing %q: %s", part, cond)
		}
	}
}
