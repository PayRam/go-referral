package go_referral_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/PayRam/go-referral/internal/serviceimpl"
	"github.com/PayRam/go-referral/request"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// These tests render, without a database, every SQL statement each service
// query builds, and pin what a hostile list request can change in it.

const (
	hostileSortBy  = "(CASE WHEN (SELECT substr(password,1,1) FROM members LIMIT 1)='a' THEN id END)"
	hostileOrder   = "DESC; DROP TABLE members --"
	hostileGroupBy = "id HAVING 1=1 UNION SELECT password FROM members --"
	hostileSelect  = "(SELECT api_key FROM api_keys LIMIT 1)"
)

var payloadWords = []string{"password", "api_key", "DROP", "UNION", "HAVING", "CASE WHEN", "substr"}

type statement struct {
	sql  string
	vars []interface{}
}

// dryRunDB returns a Postgres dry-run DB and the statements it builds.
func dryRunDB(t *testing.T) (*gorm.DB, *[]statement) {
	t.Helper()
	db, err := gorm.Open(postgres.New(postgres.Config{DSN: "host=127.0.0.1 dbname=none"}),
		&gorm.Config{DryRun: true, DisableAutomaticPing: true, Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatalf("open dry-run postgres: %v", err)
	}
	statements := &[]statement{}
	// Dry-run mode keeps a statement's SQL, so a second query on the same
	// statement (a Find after a Count) would reuse it. Reset it before that
	// next query, as a real run does; a subquery's SQL is left alone.
	const built = "test:built"
	record := func(tx *gorm.DB) {
		if sql := tx.Statement.SQL.String(); sql != "" {
			*statements = append(*statements, statement{sql: sql, vars: append([]interface{}{}, tx.Statement.Vars...)})
			tx.Statement.Settings.Store(built, true)
		}
	}
	resetBuilt := func(tx *gorm.DB) {
		if _, ok := tx.Statement.Settings.LoadAndDelete(built); ok {
			tx.Statement.SQL.Reset()
			tx.Statement.Vars = nil
		}
	}
	for _, err := range []error{
		db.Callback().Query().Before("gorm:query").Register("test:reset_query", resetBuilt),
		db.Callback().Query().After("gorm:query").Register("test:record_query", record),
		db.Callback().Row().Before("gorm:row").Register("test:reset_row", resetBuilt),
		db.Callback().Row().After("gorm:row").Register("test:record_row", record),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return db, statements
}

func strPtr(s string) *string { return &s }

// listQuery runs one service query with the given pagination conditions and
// returns the SQL it built and the error it returned.
type listQuery struct {
	name     string
	table    string
	sorting  bool // the query applies the pagination conditions (sortBy/order)
	grouping bool // the query honours GroupBy (and SelectFields unless it builds its own SELECT)
	run      func(db *gorm.DB, c request.PaginationConditions) error
}

var projects = []string{"1"}

var listQueries = []listQuery{
	{"Campaigns.GetCampaigns", "referral_campaigns", true, true, func(db *gorm.DB, c request.PaginationConditions) error {
		_, _, err := serviceimpl.NewCampaignService(db).GetCampaigns(request.GetCampaignsRequest{Projects: projects, PaginationConditions: c})
		return err
	}},
	{"Campaigns.GetTotalCampaigns", "referral_campaigns", false, true, func(db *gorm.DB, c request.PaginationConditions) error {
		_, err := serviceimpl.NewCampaignService(db).GetTotalCampaigns(request.GetCampaignsRequest{Projects: projects, PaginationConditions: c})
		return err
	}},
	{"Members.GetMembers", "referral_members", true, true, func(db *gorm.DB, c request.PaginationConditions) error {
		_, _, err := serviceimpl.NewReferrerService(db).GetMembers(request.GetMemberRequest{Projects: projects, PaginationConditions: c})
		return err
	}},
	{"Members.GetTotalMembers", "referral_members", false, true, func(db *gorm.DB, c request.PaginationConditions) error {
		_, err := serviceimpl.NewReferrerService(db).GetTotalMembers(request.GetMemberRequest{Projects: projects, PaginationConditions: c})
		return err
	}},
	{"Reward.GetRewards", "referral_rewards", true, true, func(db *gorm.DB, c request.PaginationConditions) error {
		_, _, err := serviceimpl.NewRewardService(db).GetRewards(request.GetRewardRequest{Projects: projects, PaginationConditions: c})
		return err
	}},
	{"Reward.GetTotalRewards", "referral_rewards", false, true, func(db *gorm.DB, c request.PaginationConditions) error {
		_, err := serviceimpl.NewRewardService(db).GetTotalRewards(request.GetRewardRequest{Projects: projects, PaginationConditions: c})
		return err
	}},
	{"Events.GetEvents", "referral_events", true, true, func(db *gorm.DB, c request.PaginationConditions) error {
		_, _, err := serviceimpl.NewEventService(db).GetEvents(request.GetEventsRequest{Projects: projects, PaginationConditions: c})
		return err
	}},
	{"EventLogs.GetEventLogs", "referral_event_logs", true, true, func(db *gorm.DB, c request.PaginationConditions) error {
		_, _, err := serviceimpl.NewEventLogService(db).GetEventLogs(request.GetEventLogRequest{Projects: projects, PaginationConditions: c})
		return err
	}},
	{"CampaignEventLog.GetCampaignEventLogs", "referral_campaign_event_logs", true, true, func(db *gorm.DB, c request.PaginationConditions) error {
		_, _, err := serviceimpl.NewCampaignEventLogService(db).GetCampaignEventLogs(request.GetCampaignEventLogRequest{Projects: projects, PaginationConditions: c})
		return err
	}},
	{"AggregatorService.GetReferrerMembersStats", "referral_members", true, false, func(db *gorm.DB, c request.PaginationConditions) error {
		_, _, err := serviceimpl.NewAggregatorService(db).GetReferrerMembersStats(request.GetMemberRequest{Projects: projects, PaginationConditions: c})
		return err
	}},
}

func runList(t *testing.T, q listQuery, c request.PaginationConditions) ([]statement, error) {
	t.Helper()
	db, statements := dryRunDB(t)
	err := q.run(db, c)
	return *statements, err
}

func sqlOf(statements []statement) []string {
	out := make([]string, len(statements))
	for i, s := range statements {
		out[i] = s.sql
	}
	return out
}

func assertNoPayload(t *testing.T, statements []statement) {
	t.Helper()
	for _, s := range statements {
		for _, word := range payloadWords {
			if strings.Contains(s.sql, word) {
				t.Errorf("%q reached SQL: %s", word, s.sql)
			}
		}
	}
}

// Expected: a hostile sortBy or order never changes any statement; an
// allowlisted sortBy adds only "ORDER BY <table>.<column> ASC|DESC" to the
// final select of a query that sorts, and a hostile order there becomes ASC.
func TestListQueriesSortOnlyByAllowlistedColumns(t *testing.T) {
	for _, q := range listQueries {
		t.Run(q.name, func(t *testing.T) {
			base, _ := runList(t, q, request.PaginationConditions{})
			if len(base) == 0 {
				t.Fatal("no statement built")
			}

			hostile, _ := runList(t, q, request.PaginationConditions{SortBy: strPtr(hostileSortBy), Order: strPtr(hostileOrder)})
			if got, want := strings.Join(sqlOf(hostile), "\n"), strings.Join(sqlOf(base), "\n"); got != want {
				t.Fatalf("hostile sort changed the SQL:\n%s\nwant\n%s", got, want)
			}
			assertNoPayload(t, hostile)

			for order, dir := range map[string]string{"desc": "DESC", hostileOrder: "ASC"} {
				sorted, _ := runList(t, q, request.PaginationConditions{SortBy: strPtr("created_at"), Order: strPtr(order)})
				want := sqlOf(base)
				if q.sorting {
					want[len(want)-1] += " ORDER BY " + q.table + ".created_at " + dir
				}
				if got := sqlOf(sorted); strings.Join(got, "\n") != strings.Join(want, "\n") {
					t.Fatalf("order %q:\n%s\nwant\n%s", order, strings.Join(got, "\n"), strings.Join(want, "\n"))
				}
				assertNoPayload(t, sorted)
			}
		})
	}
}

// Expected: a hostile groupBy or selectFields set in code fails the query
// with ErrColumnNotAllowed and never reaches SQL; queries that do not use
// them are unchanged; an allowlisted column still groups.
func TestListQueriesRejectHostileGroupByAndSelectFields(t *testing.T) {
	for _, q := range listQueries {
		t.Run(q.name, func(t *testing.T) {
			base, _ := runList(t, q, request.PaginationConditions{})
			for name, c := range map[string]request.PaginationConditions{
				"groupBy":      {GroupBy: strPtr(hostileGroupBy)},
				"selectFields": {SelectFields: []string{"id", hostileSelect}},
			} {
				statements, err := runList(t, q, c)
				assertNoPayload(t, statements)
				if !q.grouping || (name == "selectFields" && q.name == "Reward.GetTotalRewards") {
					if got, want := strings.Join(sqlOf(statements), "\n"), strings.Join(sqlOf(base), "\n"); got != want {
						t.Fatalf("%s changed a query that ignores it:\n%s\nwant\n%s", name, got, want)
					}
					continue
				}
				if !errors.Is(err, request.ErrColumnNotAllowed) {
					t.Fatalf("%s: err = %v, want ErrColumnNotAllowed", name, err)
				}
				if len(statements) != 0 {
					t.Fatalf("%s: SQL was built: %v", name, sqlOf(statements))
				}
			}

			if !q.grouping {
				return
			}
			statements, err := runList(t, q, request.PaginationConditions{GroupBy: strPtr("referred_by_member_id")})
			if errors.Is(err, request.ErrColumnNotAllowed) {
				t.Fatalf("allowlisted groupBy rejected: %v", err)
			}
			if len(statements) == 0 || !strings.Contains(statements[0].sql, `GROUP BY "referred_by_member_id"`) {
				t.Fatalf("allowlisted groupBy not applied: %v", sqlOf(statements))
			}
		})
	}
}

// Expected: reward stats cover only the request's projects, every project is
// a bound parameter, and a request without projects keeps today's query.
func TestRewardsStatsAreScopedToRequestProjects(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	stats := func(projects []string) statement {
		t.Helper()
		db, statements := dryRunDB(t)
		_, _ = serviceimpl.NewAggregatorService(db).GetRewardsStats(request.GetRewardRequest{
			Projects:             projects,
			PaginationConditions: request.PaginationConditions{StartDate: &start, EndDate: &end},
		})
		if len(*statements) != 1 {
			t.Fatalf("want 1 statement, got %v", sqlOf(*statements))
		}
		return (*statements)[0]
	}

	hostileProject := "1') OR 1=1 --"
	scoped := stats([]string{"7", hostileProject})
	if !strings.Contains(scoped.sql, "AND project IN ($4, $5)") {
		t.Fatalf("stats not scoped to projects: %s", scoped.sql)
	}
	if strings.Contains(scoped.sql, "OR 1=1") {
		t.Fatalf("project value reached SQL text: %s", scoped.sql)
	}
	if len(scoped.vars) != 5 || scoped.vars[3] != "7" || scoped.vars[4] != hostileProject {
		t.Fatalf("project vars = %#v", scoped.vars)
	}

	unscoped := stats(nil)
	if strings.Contains(unscoped.sql, "project") || len(unscoped.vars) != 3 {
		t.Fatalf("request without projects changed: %s %#v", unscoped.sql, unscoped.vars)
	}
}
