# go-referral

Referral campaigns, members, events and rewards for Go services, on GORM.

## List queries: what a client can control

Every `Get*Request` embeds `request.PaginationConditions`, which Gin binds from
the query string. Since v1.4.0 nothing a client sends reaches SQL as text:

- `sortBy` sorts only by a column in the list's allowlist
  (`request.MemberSortColumns`, `CampaignSortColumns`, `RewardSortColumns`,
  `EventSortColumns`, `EventLogSortColumns`, `CampaignEventLogSortColumns`).
  Keys are the snake_case column names (`created_at`, `id`, ...); the
  table-qualified column (`referral_members.created_at`) is also accepted. Any
  other value is ignored and the list is returned unsorted, as when `sortBy`
  is omitted.
- `order` is `ASC` or `DESC` in any case; anything else means `ASC`.
- `name` and `currencyCode` filters match `%` and `_` literally.
- `GroupBy` and `SelectFields` are never bound from a request (`form:"-"`,
  `json:"-"`). Your own code may still set them, to one plain column the
  library allows (for example `referred_by_member_id` or
  `rewarded_member_id`); any other value fails the query with
  `request.ErrColumnNotAllowed`.

`request.ApplyPaginationConditions(query, conditions, sortColumns)` takes the
allowlist to sort by. Called without one, it accepts only a table-qualified
column of one of the lists above.

`AggregatorService.GetRewardsStats` covers only the request's `Projects` when
it names any.
