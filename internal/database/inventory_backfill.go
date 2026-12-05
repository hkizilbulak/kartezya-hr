package database

import (
	"encoding/json"
	"fmt"
	"log"
	"time"

	"kartezya-hr/internal/domain"

	"gorm.io/gorm"
)

type auditInventorySnapshot struct {
	EmployeeID     *uint      `json:"employee_id"`
	AssignmentDate *time.Time `json:"assignment_date"`
	Notes          string     `json:"notes"`
}

type inventoryAuditRow struct {
	ID          uint      `gorm:"column:id"`
	EntityID    uint      `gorm:"column:entity_id"`
	Action      string    `gorm:"column:action"`
	OldValue    string    `gorm:"column:old_value"`
	NewValue    string    `gorm:"column:new_value"`
	CreatedDate time.Time `gorm:"column:created_date"`
}

// BackfillInventoryHistories creates initial assignment history records for existing inventory items
// that have no history entries yet:
//  1. Active assigned items (employee_id IS NOT NULL) -> open ASSIGNED history record.
//  2. Legacy returned/unassigned items (employee_id IS NULL) -> recovers the last known employee
//     from hr_audit_logs (entity_name = 'InventoryItem') and creates a closed RETURNED/DAMAGED history record.
func BackfillInventoryHistories(db *gorm.DB) (int64, error) {
	if db == nil {
		return 0, fmt.Errorf("database is nil")
	}

	if !db.Migrator().HasTable(&domain.InventoryItem{}) || !db.Migrator().HasTable(&domain.InventoryAssignmentHistory{}) {
		return 0, nil
	}

	inventoryTable := domain.GetTableName("inventory_items")
	historyTable := domain.GetTableName("inventory_assignment_histories")

	var totalCount int64

	// Pass 1: Backfill currently assigned items without history
	var assignedItems []domain.InventoryItem
	err := db.Table(inventoryTable).
		Where("employee_id IS NOT NULL AND deleted = ?", false).
		Where("id NOT IN (SELECT DISTINCT inventory_item_id FROM " + historyTable + " WHERE deleted = false)").
		Find(&assignedItems).Error
	if err != nil {
		return 0, fmt.Errorf("failed to check existing assigned inventory items for history backfill: %w", err)
	}

	if len(assignedItems) > 0 {
		err = db.Transaction(func(tx *gorm.DB) error {
			for _, item := range assignedItems {
				asgnDate := item.AssignmentDate
				if asgnDate == nil {
					t := item.CreatedAt
					asgnDate = &t
				}
				history := domain.InventoryAssignmentHistory{
					AuditableModel: domain.AuditableModel{
						CreatedBy: "SYSTEM_BACKFILL",
					},
					InventoryItemID: item.ID,
					EmployeeID:      item.EmployeeID,
					Status:          item.Status,
					Action:          "ASSIGNED",
					AssignmentDate:  asgnDate,
					Notes:           item.Notes,
				}
				if err := tx.Create(&history).Error; err != nil {
					return fmt.Errorf("failed to create backfill history for inventory item %d: %w", item.ID, err)
				}
				totalCount++
			}
			return nil
		})
		if err != nil {
			return totalCount, err
		}
	}

	// Pass 2: Recover history for previously returned/unassigned items from audit logs
	auditTable := domain.GetTableName("hr_audit_logs")
	if db.Migrator().HasTable(auditTable) {
		var unassignedItems []domain.InventoryItem
		err := db.Table(inventoryTable).
			Where("employee_id IS NULL AND deleted = ?", false).
			Where("id NOT IN (SELECT DISTINCT inventory_item_id FROM " + historyTable + " WHERE deleted = false)").
			Find(&unassignedItems).Error
		if err != nil {
			log.Printf("Warning: failed to query unassigned inventory items for audit backfill: %v", err)
		} else if len(unassignedItems) > 0 {
			itemIDs := make([]uint, 0, len(unassignedItems))
			for _, it := range unassignedItems {
				itemIDs = append(itemIDs, it.ID)
			}

			var auditRows []inventoryAuditRow
			if err := db.Table(auditTable).
				Select("id, entity_id, action, old_value, new_value, created_date").
				Where("entity_name = ? AND entity_id IN ?", "InventoryItem", itemIDs).
				Order("created_date DESC, id DESC").
				Find(&auditRows).Error; err != nil {
				log.Printf("Warning: failed to query audit logs for inventory history backfill: %v", err)
			} else {
				auditsByItem := make(map[uint][]inventoryAuditRow, len(unassignedItems))
				for _, row := range auditRows {
					auditsByItem[row.EntityID] = append(auditsByItem[row.EntityID], row)
				}

				empTable := domain.GetTableName("hr_employees")
				recoveredCount := int64(0)

				for _, item := range unassignedItems {
					rows := auditsByItem[item.ID]
					if len(rows) == 0 {
						continue
					}

					var recoveredEmpID *uint
					var recoveredAsgnDate *time.Time
					var recoveredReturnDate *time.Time
					var recoveredNotes string

					for _, row := range rows {
						var oldSnap auditInventorySnapshot
						if row.OldValue != "" && json.Unmarshal([]byte(row.OldValue), &oldSnap) == nil {
							if oldSnap.EmployeeID != nil && *oldSnap.EmployeeID > 0 {
								recoveredEmpID = oldSnap.EmployeeID
								recoveredAsgnDate = oldSnap.AssignmentDate
								recoveredNotes = oldSnap.Notes
								t := row.CreatedDate
								recoveredReturnDate = &t
								break
							}
						}
						var newSnap auditInventorySnapshot
						if row.NewValue != "" && json.Unmarshal([]byte(row.NewValue), &newSnap) == nil {
							if newSnap.EmployeeID != nil && *newSnap.EmployeeID > 0 {
								recoveredEmpID = newSnap.EmployeeID
								recoveredAsgnDate = newSnap.AssignmentDate
								recoveredNotes = newSnap.Notes
								t := item.UpdatedAt
								recoveredReturnDate = &t
								break
							}
						}
					}

					if recoveredEmpID == nil {
						continue
					}

					// Verify employee still exists to satisfy FK constraints
					var empCount int64
					if err := db.Table(empTable).Where("id = ?", *recoveredEmpID).Count(&empCount).Error; err != nil || empCount == 0 {
						continue
					}

					if recoveredAsgnDate == nil {
						t := item.CreatedAt
						recoveredAsgnDate = &t
					}
					if recoveredReturnDate == nil || recoveredReturnDate.IsZero() {
						t := item.UpdatedAt
						recoveredReturnDate = &t
					}

					action := "RETURNED"
					if item.Status == domain.InventoryStatusDamaged {
						action = "DAMAGED"
					}
					notes := item.Notes
					if notes == "" {
						notes = recoveredNotes
					}

					history := domain.InventoryAssignmentHistory{
						AuditableModel: domain.AuditableModel{
							CreatedBy: "SYSTEM_BACKFILL_AUDIT",
						},
						InventoryItemID: item.ID,
						EmployeeID:      recoveredEmpID,
						Status:          item.Status,
						Action:          action,
						AssignmentDate:  recoveredAsgnDate,
						ReturnDate:      recoveredReturnDate,
						Notes:           notes,
					}
					if err := db.Create(&history).Error; err != nil {
						log.Printf("Warning: failed to create audit-recovered history for inventory item %d: %v", item.ID, err)
						continue
					}
					recoveredCount++
					totalCount++
				}

				if recoveredCount > 0 {
					log.Printf("Recovered assignment history from audit logs for %d previously returned inventory items", recoveredCount)
				}
			}
		}
	}

	if totalCount > 0 {
		log.Printf("Backfilled assignment history for %d existing inventory items", totalCount)
	}
	return totalCount, nil
}
