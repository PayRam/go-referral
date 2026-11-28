package request

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"
)

type PaginationConditions struct {
	Limit         *int       `form:"limit"`         // Pagination limit
	Offset        *int       `form:"offset"`        // Pagination offset (optional when using ID-based)
	SortBy        *string    `form:"sortBy"`        // A key (or column) of the list's SortColumns; anything else is ignored
	Order         *string    `form:"order"`         // ASC or DESC (any case); anything else means ASC
	GreaterThanID *uint      `form:"greaterThanID"` // For ID-based pagination
	LessThanID    *uint      `form:"lessThanID"`    // For reverse ID-based pagination
	CreatedAfter  *time.Time `form:"createdAfter"`  // Filter records created after this date
	CreatedBefore *time.Time `form:"createdBefore"` // Filter records created before this date
	UpdatedAfter  *time.Time `form:"updatedAfter"`  // Filter records updated after this date
	UpdatedBefore *time.Time `form:"updatedBefore"` // Filter records updated before this date
	StartDate     *time.Time `form:"startDate"`     // Filter records created after this date
	EndDate       *time.Time `form:"endDate"`       // Filter records created after this date

	// GroupBy and SelectFields are for the caller's own code (for example a
	// count of distinct referrers), never for a client: they are not bound
	// from a query string or a JSON body. Each value must be one of the
	// library's group columns (see groupColumns); any other value fails the
	// query with ErrColumnNotAllowed instead of reaching SQL.
	GroupBy      *string  `form:"-" json:"-"`
	SelectFields []string `form:"-" json:"-"`
}

// ErrColumnNotAllowed is returned by a query whose GroupBy or SelectFields
// names something other than one of the library's group columns.
var ErrColumnNotAllowed = errors.New("go-referral: column not allowed")

// SortColumns maps the sortBy values a list accepts to the column each one
// sorts by. GORM's Order takes raw SQL, so the column written into ORDER BY
// always comes from this map, never from the request. Columns are
// table-qualified so they stay unambiguous in queries that join tables.
type SortColumns map[string]string

// The sort allowlist of each list. Keys are the snake_case column names, the
// only form that ever worked (earlier versions pasted sortBy into ORDER BY).
var (
	MemberSortColumns = SortColumns{
		"id":           "referral_members.id",
		"created_at":   "referral_members.created_at",
		"updated_at":   "referral_members.updated_at",
		"reference_id": "referral_members.reference_id",
		"email":        "referral_members.email",
		"code":         "referral_members.code",
		"status":       "referral_members.status",
	}
	CampaignSortColumns = SortColumns{
		"id":         "referral_campaigns.id",
		"created_at": "referral_campaigns.created_at",
		"updated_at": "referral_campaigns.updated_at",
		"name":       "referral_campaigns.name",
		"status":     "referral_campaigns.status",
		"start_date": "referral_campaigns.start_date",
		"end_date":   "referral_campaigns.end_date",
	}
	RewardSortColumns = SortColumns{
		"id":          "referral_rewards.id",
		"created_at":  "referral_rewards.created_at",
		"updated_at":  "referral_rewards.updated_at",
		"amount":      "referral_rewards.amount",
		"status":      "referral_rewards.status",
		"campaign_id": "referral_rewards.campaign_id",
	}
	EventSortColumns = SortColumns{
		"id":         "referral_events.id",
		"created_at": "referral_events.created_at",
		"updated_at": "referral_events.updated_at",
		"key":        "referral_events.key",
		"name":       "referral_events.name",
		"event_type": "referral_events.event_type",
	}
	EventLogSortColumns = SortColumns{
		"id":                  "referral_event_logs.id",
		"created_at":          "referral_event_logs.created_at",
		"updated_at":          "referral_event_logs.updated_at",
		"event_key":           "referral_event_logs.event_key",
		"member_reference_id": "referral_event_logs.member_reference_id",
		"status":              "referral_event_logs.status",
		"triggered_at":        "referral_event_logs.triggered_at",
	}
	CampaignEventLogSortColumns = SortColumns{
		"id":          "referral_campaign_event_logs.id",
		"created_at":  "referral_campaign_event_logs.created_at",
		"updated_at":  "referral_campaign_event_logs.updated_at",
		"campaign_id": "referral_campaign_event_logs.campaign_id",
		"event_id":    "referral_campaign_event_logs.event_id",
		"member_id":   "referral_campaign_event_logs.member_id",
		"status":      "referral_campaign_event_logs.status",
	}
)

// librarySortColumns accepts any column of any list above, by its qualified
// name only. ApplyPaginationConditions uses it when the caller names no list.
var librarySortColumns = func() SortColumns {
	all := SortColumns{}
	for _, list := range []SortColumns{MemberSortColumns, CampaignSortColumns, RewardSortColumns,
		EventSortColumns, EventLogSortColumns, CampaignEventLogSortColumns} {
		for _, column := range list {
			all[column] = column
		}
	}
	return all
}()

// column returns the column sortBy names: a key, matched case-insensitively
// and ignoring surrounding spaces, or one of the map's columns itself (so a
// value the caller already resolved to its column keeps working).
func (c SortColumns) column(sortBy string) (string, bool) {
	name := strings.ToLower(strings.TrimSpace(sortBy))
	if column, ok := c[name]; ok {
		return column, true
	}
	for _, column := range c {
		if column == name {
			return column, true
		}
	}
	return "", false
}

// sortOrder returns DESC for "desc" in any case, otherwise ASC.
func sortOrder(order *string) string {
	if order != nil && strings.EqualFold(strings.TrimSpace(*order), "DESC") {
		return "DESC"
	}
	return "ASC"
}

// applySort orders the query by the column SortBy names in columns. An unknown
// or missing SortBy adds no ORDER BY, the same as omitting it.
func applySort(query *gorm.DB, conditions PaginationConditions, columns SortColumns) *gorm.DB {
	if conditions.SortBy == nil {
		return query
	}
	column, ok := columns.column(*conditions.SortBy)
	if !ok {
		return query
	}
	return query.Order(column + " " + sortOrder(conditions.Order))
}

// groupColumns are the only values GroupBy and SelectFields may hold: plain
// columns of the library's tables that a caller groups or counts by.
var groupColumns = map[string]bool{
	"project":                         true,
	"status":                          true,
	"currency_code":                   true,
	"campaign_id":                     true,
	"event_id":                        true,
	"event_key":                       true,
	"event_type":                      true,
	"member_id":                       true,
	"member_reference_id":             true,
	"referred_by_member_id":           true,
	"referred_by_member_reference_id": true,
	"rewarded_member_id":              true,
	"rewarded_member_reference_id":    true,
	"related_member_id":               true,
	"related_member_reference_id":     true,
}

// ApplySelectFields selects only the given columns. Each must be a group
// column (see groupColumns); otherwise the query fails with
// ErrColumnNotAllowed and nothing from the value reaches SQL.
func ApplySelectFields(query *gorm.DB, selectFields []string) *gorm.DB {
	if len(selectFields) == 0 {
		return query
	}
	for _, field := range selectFields {
		if !groupColumns[field] {
			_ = query.AddError(fmt.Errorf("%w: selectFields %q", ErrColumnNotAllowed, field))
			return query
		}
	}
	return query.Select(selectFields)
}

// ApplyGroupBy groups by the given column. It must be a group column (see
// groupColumns); otherwise the query fails with ErrColumnNotAllowed.
func ApplyGroupBy(query *gorm.DB, groupBy *string) *gorm.DB {
	if groupBy == nil || *groupBy == "" {
		return query
	}
	if !groupColumns[*groupBy] {
		_ = query.AddError(fmt.Errorf("%w: groupBy %q", ErrColumnNotAllowed, *groupBy))
		return query
	}
	return query.Group(*groupBy)
}

// ApplyPaginationConditions applies the filters, offset, limit and sort of
// conditions. SortBy is applied only when it names a column of sortColumns
// (the list's allowlist, e.g. MemberSortColumns); with no sortColumns given,
// only a table-qualified column of one of the library's lists is accepted.
// Order is always exactly ASC or DESC.
func ApplyPaginationConditions(query *gorm.DB, conditions PaginationConditions, sortColumns ...SortColumns) *gorm.DB {
	// Count total records (optional based on use case)
	if conditions.Offset != nil && *conditions.Offset > 0 {
		query = query.Offset(*conditions.Offset)
	}

	// Apply ID-based pagination
	if conditions.GreaterThanID != nil {
		query = query.Where("id > ?", *conditions.GreaterThanID)
	}
	if conditions.LessThanID != nil {
		query = query.Where("id < ?", *conditions.LessThanID)
	}

	// Apply date filters
	if conditions.CreatedAfter != nil {
		query = query.Where("created_at > ?", *conditions.CreatedAfter)
	}
	if conditions.CreatedBefore != nil {
		query = query.Where("created_at < ?", *conditions.CreatedBefore)
	}
	if conditions.UpdatedAfter != nil {
		query = query.Where("updated_at > ?", *conditions.UpdatedAfter)
	}
	if conditions.UpdatedBefore != nil {
		query = query.Where("updated_at < ?", *conditions.UpdatedBefore)
	}

	if conditions.StartDate != nil {
		query = query.Where("created_at >= ?", *conditions.StartDate)
	}
	if conditions.EndDate != nil {
		query = query.Where("created_at <= ?", *conditions.EndDate)
	}

	columns := librarySortColumns
	if len(sortColumns) > 0 {
		columns = sortColumns[0]
	}
	query = applySort(query, conditions, columns)

	// Apply limit
	if conditions.Limit != nil && *conditions.Limit > 0 {
		query = query.Limit(*conditions.Limit)
	}

	return query
}

// likeContains is a LIKE condition on column matching values that contain
// the filter literally: %, _ and \ in the value are escaped, so a filter is
// never read as a wildcard. ESCAPE is stated because SQLite has no default.
func likeContains(query *gorm.DB, column, value string) *gorm.DB {
	return query.Where(column+` LIKE ? ESCAPE '\'`, "%"+likeEscaper.Replace(value)+"%")
}

var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
