package request

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

const (
	hostileSortBy  = "(CASE WHEN (SELECT substr(password,1,1) FROM members LIMIT 1)='a' THEN id END)"
	hostileOrder   = "DESC; DROP TABLE members --"
	hostileGroupBy = "id HAVING 1=1 UNION SELECT password FROM members --"
	hostileSelect  = "(SELECT api_key FROM api_keys LIMIT 1)"
)

func dryRunDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: "host=127.0.0.1 dbname=none"}),
		&gorm.Config{DryRun: true, DisableAutomaticPing: true, Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatalf("open dry-run postgres: %v", err)
	}
	return db
}

func strPtr(s string) *string { return &s }

// Expected: a query string can set sortBy and order, but never groupBy or
// selectFields, on any list request the library defines.
func TestQueryStringCannotSetGroupByOrSelectFields(t *testing.T) {
	gin.SetMode(gin.TestMode)
	query := "?sortBy=created_at&order=desc&groupBy=" + strings.ReplaceAll(hostileGroupBy, " ", "+") +
		"&selectFields=password&selectFields=" + strings.ReplaceAll(hostileSelect, " ", "+")
	requests := map[string]func() PaginationConditions{
		"GetMemberRequest":    func() PaginationConditions { return bindQuery[GetMemberRequest](t, query).PaginationConditions },
		"GetCampaignsRequest": func() PaginationConditions { return bindQuery[GetCampaignsRequest](t, query).PaginationConditions },
		"GetRewardRequest":    func() PaginationConditions { return bindQuery[GetRewardRequest](t, query).PaginationConditions },
		"GetEventsRequest":    func() PaginationConditions { return bindQuery[GetEventsRequest](t, query).PaginationConditions },
		"GetEventLogRequest":  func() PaginationConditions { return bindQuery[GetEventLogRequest](t, query).PaginationConditions },
		"GetCampaignEventLogRequest": func() PaginationConditions {
			return bindQuery[GetCampaignEventLogRequest](t, query).PaginationConditions
		},
	}
	for name, bind := range requests {
		t.Run(name, func(t *testing.T) {
			c := bind()
			if c.GroupBy != nil || c.SelectFields != nil {
				t.Fatalf("query string set groupBy=%v selectFields=%v", c.GroupBy, c.SelectFields)
			}
			if c.SortBy == nil || *c.SortBy != "created_at" || c.Order == nil || *c.Order != "desc" {
				t.Fatalf("sortBy/order should still bind, got %v %v", c.SortBy, c.Order)
			}
		})
	}
}

// Expected: a JSON body cannot set groupBy or selectFields either.
func TestJSONBodyCannotSetGroupByOrSelectFields(t *testing.T) {
	gin.SetMode(gin.TestMode)
	body := `{"PaginationConditions":{"GroupBy":"` + hostileGroupBy + `","groupBy":"x","SelectFields":["password"],"selectFields":["password"],"SortBy":"id"}}`
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	var req GetMemberRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		t.Fatalf("bind: %v", err)
	}
	if req.PaginationConditions.GroupBy != nil || req.PaginationConditions.SelectFields != nil {
		t.Fatalf("JSON set groupBy=%v selectFields=%v", req.PaginationConditions.GroupBy, req.PaginationConditions.SelectFields)
	}
	if req.PaginationConditions.SortBy == nil || *req.PaginationConditions.SortBy != "id" {
		t.Fatalf("sortBy should still bind from JSON, got %v", req.PaginationConditions.SortBy)
	}
}

func bindQuery[T any](t *testing.T, query string) T {
	t.Helper()
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/"+query, nil)
	var req T
	if err := ctx.ShouldBindQuery(&req); err != nil {
		t.Fatalf("bind: %v", err)
	}
	return req
}

func membersSQL(t *testing.T, c PaginationConditions, sortColumns ...SortColumns) (string, error) {
	t.Helper()
	query := dryRunDB(t).Table("referral_members")
	query = ApplySelectFields(query, c.SelectFields)
	query = ApplyGroupBy(query, c.GroupBy)
	query = ApplyPaginationConditions(query, c, sortColumns...)
	var rows []map[string]interface{}
	result := query.Find(&rows)
	return result.Statement.SQL.String(), result.Error
}

// Expected: ORDER BY only ever holds an allowlisted column and ASC or DESC.
func TestSortIsAllowlisted(t *testing.T) {
	base, _ := membersSQL(t, PaginationConditions{}, MemberSortColumns)
	cases := []struct {
		name          string
		sortBy, order *string
		sortColumns   []SortColumns
		wantOrderBy   string // "" means no ORDER BY
	}{
		{"hostile sortBy is dropped", strPtr(hostileSortBy), strPtr("DESC"), []SortColumns{MemberSortColumns}, ""},
		{"column of another table is dropped", strPtr("password"), nil, []SortColumns{MemberSortColumns}, ""},
		{"column of another list is dropped", strPtr("referral_rewards.amount"), nil, []SortColumns{MemberSortColumns}, ""},
		{"key, desc", strPtr("created_at"), strPtr("desc"), []SortColumns{MemberSortColumns}, "referral_members.created_at DESC"},
		{"key, no order is ASC", strPtr("id"), nil, []SortColumns{MemberSortColumns}, "referral_members.id ASC"},
		{"key, hostile order is ASC", strPtr("email"), strPtr(hostileOrder), []SortColumns{MemberSortColumns}, "referral_members.email ASC"},
		{"case and spaces", strPtr(" Reference_ID "), strPtr(" DESC "), []SortColumns{MemberSortColumns}, "referral_members.reference_id DESC"},
		{"already-resolved column", strPtr("referral_members.created_at"), strPtr("DESC"), []SortColumns{MemberSortColumns}, "referral_members.created_at DESC"},
		{"no list: qualified library column", strPtr("referral_members.created_at"), strPtr("DESC"), nil, "referral_members.created_at DESC"},
		{"no list: bare key is dropped", strPtr("created_at"), nil, nil, ""},
		{"no list: hostile sortBy is dropped", strPtr(hostileSortBy), nil, nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sql, err := membersSQL(t, PaginationConditions{SortBy: tc.sortBy, Order: tc.order}, tc.sortColumns...)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			want := base
			if tc.wantOrderBy != "" {
				want = base + " ORDER BY " + tc.wantOrderBy
			}
			if sql != want {
				t.Fatalf("SQL = %s\nwant  %s", sql, want)
			}
		})
	}
}

// Expected: groupBy and selectFields reach SQL only as one of the library's
// group columns; anything else fails the query before SQL is built.
func TestGroupByAndSelectFieldsAreAllowlisted(t *testing.T) {
	sql, err := membersSQL(t, PaginationConditions{GroupBy: strPtr("referred_by_member_id"), SelectFields: []string{"referred_by_member_id"}})
	if err != nil {
		t.Fatalf("allowed column failed: %v", err)
	}
	if want := `SELECT referred_by_member_id FROM "referral_members" GROUP BY "referred_by_member_id"`; sql != want {
		t.Fatalf("SQL = %s\nwant  %s", sql, want)
	}

	for name, c := range map[string]PaginationConditions{
		"hostile groupBy":      {GroupBy: strPtr(hostileGroupBy)},
		"hostile selectFields": {SelectFields: []string{"id", hostileSelect}},
		"unknown column":       {SelectFields: []string{"password"}},
	} {
		t.Run(name, func(t *testing.T) {
			sql, err := membersSQL(t, c)
			if !errors.Is(err, ErrColumnNotAllowed) {
				t.Fatalf("err = %v, want ErrColumnNotAllowed", err)
			}
			if sql != "" {
				t.Fatalf("SQL was built: %s", sql)
			}
		})
	}
}

// Expected: % and _ in a name filter match themselves, not any text.
func TestNameFiltersEscapeWildcards(t *testing.T) {
	name := `50%_off\`
	var rows []map[string]interface{}
	campaigns := ApplyGetCampaignRequest(GetCampaignsRequest{Name: &name, CurrencyCode: strPtr("US_")}, dryRunDB(t).Table("referral_campaigns")).Find(&rows)
	wantSQL := `SELECT * FROM "referral_campaigns" WHERE referral_campaigns.name LIKE $1 ESCAPE '\' AND referral_campaigns.currency_code LIKE $2 ESCAPE '\'`
	if got := campaigns.Statement.SQL.String(); got != wantSQL {
		t.Fatalf("SQL = %s\nwant  %s", got, wantSQL)
	}
	if got := campaigns.Statement.Vars; len(got) != 2 || got[0] != `%50\%\_off\\%` || got[1] != `%US\_%` {
		t.Fatalf("vars = %#v", got)
	}

	events := ApplyGetEventRequest(GetEventsRequest{Name: &name}, dryRunDB(t).Table("referral_events")).Find(&rows)
	if got := events.Statement.Vars; len(got) != 1 || got[0] != `%50\%\_off\\%` {
		t.Fatalf("event vars = %#v", got)
	}
}
