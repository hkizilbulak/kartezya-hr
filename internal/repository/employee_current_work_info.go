package repository

import (
	"fmt"

	"kartezya-hr/internal/domain"
)

// Current work information is the source of truth for Employees list filters on
// company, department, manager and job title.
//
// Definition (identical everywhere): the employee's latest non-deleted
// hr_employee_work_information row by start_date, with id as tie-breaker.
// This is the same row the Employees list displays (WorkInformationRepository.GetByEmployeeID
// returns rows ordered start_date DESC, id DESC and the list takes the first one).
//
// Without this restriction a filter matches ANY historical work record, e.g. an
// employee who was an intern and is now a junior developer still shows up when
// filtering by the intern job title.

// currentWorkInformationCondition returns a SQL predicate that restricts the given
// work-information alias (or table name) to the employee's current row.
// Example: "wi" -> "wi.id = (SELECT cwi.id FROM hr_employee_work_information cwi ...)".
func currentWorkInformationCondition(wiAlias string) string {
	return fmt.Sprintf(`%s.id = (
				SELECT cwi.id FROM %s cwi
				WHERE cwi.employee_id = %s.employee_id
				AND cwi.deleted = false
				ORDER BY cwi.start_date DESC, cwi.id DESC
				LIMIT 1
			)`,
		wiAlias,
		domain.GetTableName("hr_employee_work_information"),
		wiAlias)
}
