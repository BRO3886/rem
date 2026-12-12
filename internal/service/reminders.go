//go:build darwin

package service

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	eventkit "github.com/BRO3886/go-eventkit"
	"github.com/BRO3886/go-eventkit/reminders"
	"github.com/BRO3886/rem/internal/reminder"
)

// ReminderService provides operations for reminders using go-eventkit for
// all reads and writes, including flagged operations via the private
// ReminderKit bridge.
type ReminderService struct {
	client *reminders.Client
}

// NewReminderService creates a new ReminderService.
func NewReminderService(client *reminders.Client) *ReminderService {
	return &ReminderService{client: client}
}

// CreateReminder creates a new reminder and returns its ID.
func (s *ReminderService) CreateReminder(r *reminder.Reminder) (string, error) {
	if r.Name == "" {
		return "", fmt.Errorf("reminder name is required")
	}

	input := reminders.CreateReminderInput{
		Title:         r.Name,
		Notes:         r.Body,
		ListName:      r.ListName,
		DueDate:       r.DueDate,
		DueDateAllDay: r.AllDay,
		Priority:      reminders.Priority(r.Priority),
	}

	if r.RemindMeDate != nil {
		input.RemindMeDate = r.RemindMeDate
	}

	if r.URL != "" {
		input.URL = r.URL
	}

	for _, a := range r.Alarms {
		input.Alarms = append(input.Alarms, toEventKitAlarm(a))
	}

	for _, rr := range r.RecurrenceRules {
		input.RecurrenceRules = append(input.RecurrenceRules, toEventKitRecurrenceRule(rr))
	}

	created, err := s.client.CreateReminder(input)
	if err != nil {
		return "", fmt.Errorf("failed to create reminder: %w", err)
	}

	if len(r.Tags) > 0 {
		tags := r.Tags
		_, err := s.client.UpdateReminder(created.ID, reminders.UpdateReminderInput{Tags: &tags})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Warning: reminder created but tags could not be saved (private API may be unavailable)\n")
		}
	}

	if r.Flagged {
		flagged := true
		_, err := s.client.UpdateReminder(created.ID, reminders.UpdateReminderInput{Flagged: &flagged})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Warning: reminder created but flag could not be saved (private API may be unavailable)\n")
		}
	}

	return created.ID, nil
}

// GetReminder retrieves a single reminder by ID or ID prefix.
func (s *ReminderService) GetReminder(id string) (*reminder.Reminder, error) {
	r, err := s.client.Reminder(id)
	if err != nil {
		if amb := ambiguousIDError(err); amb != nil {
			return nil, amb
		}
		return nil, fmt.Errorf("reminder not found: %s: %w", id, err)
	}
	return fromEventKitReminder(r), nil
}

// maxAmbiguousCandidates caps how many matches an ambiguous-ID error lists.
const maxAmbiguousCandidates = 10

// AmbiguousIDError reports an ID prefix that matches more than one reminder.
// Commands must never act on one of the candidates; the user picks.
type AmbiguousIDError struct {
	Prefix     string
	Candidates []*reminder.Reminder
}

func (e *AmbiguousIDError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "ID prefix %q is ambiguous: it matches %d reminders.\n", e.Prefix, len(e.Candidates))
	for i, c := range e.Candidates {
		if i == maxAmbiguousCandidates {
			fmt.Fprintf(&b, "  ...and %d more\n", len(e.Candidates)-maxAmbiguousCandidates)
			break
		}
		fmt.Fprintf(&b, "  %s  %s  (%s)\n", c.ID, c.Name, c.ListName)
	}
	b.WriteString("Use a longer prefix or the full ID.")
	return b.String()
}

// ambiguousIDError converts go-eventkit's ambiguous-prefix error, or returns
// nil for any other error.
func ambiguousIDError(err error) *AmbiguousIDError {
	var ekErr *reminders.AmbiguousIDError
	if !errors.As(err, &ekErr) {
		return nil
	}
	amb := &AmbiguousIDError{Prefix: ekErr.Prefix}
	for i := range ekErr.Candidates {
		amb.Candidates = append(amb.Candidates, fromEventKitReminder(&ekErr.Candidates[i]))
	}
	return amb
}

// ListReminders returns reminders matching the given filter.
func (s *ReminderService) ListReminders(filter *reminder.ListFilter) ([]*reminder.Reminder, error) {
	var opts []reminders.ListOption

	if filter != nil {
		if filter.ListName != "" {
			opts = append(opts, reminders.WithList(filter.ListName))
		}
		if filter.Completed != nil {
			opts = append(opts, reminders.WithCompleted(*filter.Completed))
		}
		if filter.SearchQuery != "" {
			opts = append(opts, reminders.WithSearch(filter.SearchQuery))
		}
		if filter.DueBefore != nil {
			opts = append(opts, reminders.WithDueBefore(*filter.DueBefore))
		}
		if filter.DueAfter != nil {
			opts = append(opts, reminders.WithDueAfter(*filter.DueAfter))
		}
		if len(filter.Tags) > 0 {
			opts = append(opts, reminders.WithTags(filter.Tags...))
		}
	}

	ekReminders, err := s.client.Reminders(opts...)
	if err != nil {
		return nil, fmt.Errorf("failed to list reminders: %w", err)
	}

	// Apply flagged filter — go-eventkit reads the flagged property via the
	// private ReminderKit bridge, so it's already populated on each Reminder.
	needsFlagged := filter != nil && filter.Flagged != nil && *filter.Flagged

	result := make([]*reminder.Reminder, 0, len(ekReminders))
	for i := range ekReminders {
		r := fromEventKitReminder(&ekReminders[i])

		if needsFlagged && !r.Flagged {
			continue
		}

		result = append(result, r)
	}

	sortReminders(result)

	return result, nil
}

// sortReminders sorts by due date ascending (nil last), then priority (higher first, none last).
func sortReminders(result []*reminder.Reminder) {
	sort.SliceStable(result, func(i, j int) bool {
		ri, rj := result[i], result[j]

		switch {
		case ri.DueDate == nil && rj.DueDate == nil:
			// fall through to priority
		case ri.DueDate == nil:
			return false
		case rj.DueDate == nil:
			return true
		default:
			if !ri.DueDate.Equal(*rj.DueDate) {
				return ri.DueDate.Before(*rj.DueDate)
			}
		}

		// Priority 0 (none) sorts last; otherwise lower value = higher priority
		if ri.Priority == reminder.PriorityNone {
			return false
		}
		if rj.Priority == reminder.PriorityNone {
			return true
		}
		return ri.Priority < rj.Priority
	})
}

// UpdateReminder updates properties of an existing reminder.
func (s *ReminderService) UpdateReminder(id string, updates map[string]any) error {
	// A move involving a shared list cannot be done natively: ReminderKit
	// rejects it at the account-capability level, and Apple's own paths
	// (Reminders.app, AppleScript) fall back to copy + delete. Detect the
	// boundary up front and do the same, warning that the ID changes.
	// Detection errors fall through to the native move so plain moves are
	// never blocked by the sharing check.
	if v, ok := updates["list"]; ok {
		if sharedList, crosses := s.MoveCrossesSharedList(id, v.(string)); crosses {
			delete(updates, "list")
			if len(updates) > 0 {
				if err := s.UpdateReminder(id, updates); err != nil {
					return err
				}
			}
			return s.moveViaCopy(id, v.(string), sharedList)
		}
	}

	var pendingTags *[]string
	var pendingFlagged *bool
	input := reminders.UpdateReminderInput{}

	for key, value := range updates {
		switch key {
		case "name":
			v := value.(string)
			input.Title = &v
		case "body":
			v := value.(string)
			input.Notes = &v
		case "due_date":
			if value == nil {
				input.ClearDueDate = true
			} else {
				t := value.(time.Time)
				input.DueDate = &t
			}
		case "due_all_day":
			// Applies to due_date: save only its calendar date.
			input.DueDateAllDay = value.(bool)
		case "remind_me_date":
			if value == nil {
				// Clear remind me date by setting to zero time
				t := time.Time{}
				input.RemindMeDate = &t
			} else {
				t := value.(time.Time)
				input.RemindMeDate = &t
			}
		case "priority":
			p := reminders.Priority(value.(reminder.Priority))
			input.Priority = &p
		case "flagged":
			v := value.(bool)
			pendingFlagged = &v
		case "completed":
			v := value.(bool)
			input.Completed = &v
		case "url":
			v := value.(string)
			input.URL = &v
		case "tags":
			if value == nil {
				empty := []string{}
				pendingTags = &empty
			} else {
				v := value.([]string)
				pendingTags = &v
			}
		case "list":
			v := value.(string)
			input.ListName = &v
		case "parent_id":
			// A full reminder ID nests this one under it; "" makes it top-level.
			v := value.(string)
			input.ParentID = &v
		case "alarms":
			if value == nil {
				empty := []reminders.Alarm{}
				input.Alarms = &empty
			} else {
				alarms := value.([]reminder.Alarm)
				ekAlarms := make([]reminders.Alarm, len(alarms))
				for i, a := range alarms {
					ekAlarms[i] = toEventKitAlarm(a)
				}
				input.Alarms = &ekAlarms
			}
		case "recurrence":
			if value == nil {
				empty := []eventkit.RecurrenceRule{}
				input.RecurrenceRules = &empty
			} else {
				rules := value.([]reminder.RecurrenceRule)
				ekRules := make([]eventkit.RecurrenceRule, len(rules))
				for i, rr := range rules {
					ekRules[i] = toEventKitRecurrenceRule(rr)
				}
				input.RecurrenceRules = &ekRules
			}
		case "recurrence_end":
			ekRules, err := s.recurrenceRulesWithEnd(id, value.(*reminder.RecurrenceEnd))
			if err != nil {
				return err
			}
			input.RecurrenceRules = &ekRules
		}
	}

	if _, err := s.client.UpdateReminder(id, input); err != nil {
		return fmt.Errorf("failed to update reminder: %w", err)
	}

	if pendingTags != nil {
		_, err := s.client.UpdateReminder(id, reminders.UpdateReminderInput{Tags: pendingTags})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Warning: reminder updated but tags could not be saved (private API may be unavailable)\n")
		}
	}

	if pendingFlagged != nil {
		_, err := s.client.UpdateReminder(id, reminders.UpdateReminderInput{Flagged: pendingFlagged})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Warning: reminder updated but flag could not be saved (private API may be unavailable)\n")
		}
	}

	return nil
}

// MoveCrossesSharedList reports whether moving the reminder to targetList
// involves a shared list on either end, and returns the name of the shared
// list. Lookup failures report false — the native move path handles its own
// errors (e.g. target list not found). Commands use this to confirm with the
// user before a move that will be performed as copy + delete.
func (s *ReminderService) MoveCrossesSharedList(id, targetList string) (string, bool) {
	r, err := s.client.Reminder(id)
	if err != nil {
		return "", false
	}
	lists, err := s.client.Lists()
	if err != nil {
		return "", false
	}
	for i := range lists {
		l := &lists[i]
		if !l.IsShared {
			continue
		}
		if strings.EqualFold(l.Title, r.List) || strings.EqualFold(l.Title, targetList) {
			return l.Title, true
		}
	}
	return "", false
}

// moveViaCopy moves a reminder to targetList by creating a copy there and
// deleting the original. The copy gets a new ID; a warning on stderr says so.
func (s *ReminderService) moveViaCopy(id, targetList, sharedList string) error {
	r, err := s.client.Reminder(id)
	if err != nil {
		return fmt.Errorf("reminder not found: %s", id)
	}

	input := reminders.CreateReminderInput{
		Title:           r.Title,
		Notes:           r.Notes,
		ListName:        targetList,
		DueDate:         r.DueDate,
		DueDateAllDay:   r.DueDateAllDay,
		RemindMeDate:    r.RemindMeDate,
		Priority:        r.Priority,
		URL:             r.URL,
		Flagged:         r.Flagged,
		Tags:            r.Tags,
		Alarms:          r.Alarms,
		RecurrenceRules: r.RecurrenceRules,
	}
	created, err := s.client.CreateReminder(input)
	if err != nil {
		return fmt.Errorf("failed to move reminder to '%s': %w", targetList, err)
	}

	if r.Completed {
		if _, err := s.client.CompleteReminder(created.ID); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: moved reminder could not be marked completed: %v\n", err)
		}
	}

	if err := s.client.DeleteReminder(r.ID); err != nil {
		return fmt.Errorf("copied reminder to '%s' (new ID: %s) but failed to delete the original: %w",
			targetList, shortIDOf(created.ID), err)
	}

	fmt.Fprintf(os.Stderr,
		"Warning: '%s' is a shared list — macOS does not support a true move, so the reminder was copied and the original deleted. New ID: %s\n",
		sharedList, shortIDOf(created.ID))
	return nil
}

// shortIDOf returns the first 8 characters of a reminder's UUID for display.
func shortIDOf(id string) string {
	s := strings.TrimPrefix(id, "x-apple-reminder://")
	if len(s) > 8 {
		return s[:8]
	}
	return s
}

// DeleteReminder deletes a reminder by ID.
func (s *ReminderService) DeleteReminder(id string) error {
	if err := s.client.DeleteReminder(id); err != nil {
		return fmt.Errorf("failed to delete reminder: %w", err)
	}
	return nil
}

// DeleteReminders deletes multiple reminders in a single batch call.
// Returns a map of reminder ID to error for any that failed.
func (s *ReminderService) DeleteReminders(ids []string) map[string]error {
	return s.client.DeleteReminders(ids)
}

// CompleteReminder marks a reminder as completed.
func (s *ReminderService) CompleteReminder(id string) error {
	if _, err := s.client.CompleteReminder(id); err != nil {
		return fmt.Errorf("failed to complete reminder: %w", err)
	}
	return nil
}

// UncompleteReminder marks a reminder as incomplete.
func (s *ReminderService) UncompleteReminder(id string) error {
	if _, err := s.client.UncompleteReminder(id); err != nil {
		return fmt.Errorf("failed to uncomplete reminder: %w", err)
	}
	return nil
}

// FlagReminder flags a reminder. It routes through UpdateReminder so the
// flagged write degrades identically to `add`/`update --flagged`: a genuine
// error (e.g. reminder not found) is fatal, but if only the private ReminderKit
// flagged write fails, it warns on stderr and still succeeds.
func (s *ReminderService) FlagReminder(id string) error {
	return s.UpdateReminder(id, map[string]any{"flagged": true})
}

// UnflagReminder removes the flag from a reminder. See FlagReminder for the
// shared degradation behavior.
func (s *ReminderService) UnflagReminder(id string) error {
	return s.UpdateReminder(id, map[string]any{"flagged": false})
}

// toEventKitAlarm converts a domain Alarm to a go-eventkit Alarm.
func toEventKitAlarm(a reminder.Alarm) reminders.Alarm {
	alarm := reminders.Alarm{
		AbsoluteDate:   a.AbsoluteDate,
		RelativeOffset: a.RelativeOffset,
	}
	if a.Location != nil {
		alarm.Location = &eventkit.StructuredLocation{
			Title:     a.Location.Title,
			Latitude:  a.Location.Latitude,
			Longitude: a.Location.Longitude,
			Radius:    a.Location.Radius,
		}
		alarm.Proximity = reminders.AlarmProximity(a.Location.Proximity)
	}
	return alarm
}

// toEventKitRecurrenceRule converts a domain RecurrenceRule to an eventkit RecurrenceRule.
func toEventKitRecurrenceRule(rr reminder.RecurrenceRule) eventkit.RecurrenceRule {
	rule := toEventKitRecurrencePattern(rr)
	rule.End = toEventKitRecurrenceEnd(rr.End)
	return rule
}

func toEventKitRecurrencePattern(rr reminder.RecurrenceRule) eventkit.RecurrenceRule {
	switch rr.Frequency {
	case reminder.FrequencyDaily:
		return eventkit.Daily(rr.Interval)
	case reminder.FrequencyWeekly:
		var days []eventkit.Weekday
		for _, d := range rr.DaysOfWeekNums {
			days = append(days, eventkit.Weekday(d))
		}
		return eventkit.Weekly(rr.Interval, days...)
	case reminder.FrequencyMonthly:
		return eventkit.Monthly(rr.Interval, rr.DaysOfMonth...)
	case reminder.FrequencyYearly:
		return eventkit.Yearly(rr.Interval)
	default:
		return eventkit.Daily(1)
	}
}

func toEventKitRecurrenceEnd(end *reminder.RecurrenceEnd) *eventkit.RecurrenceEnd {
	if end == nil {
		return nil
	}
	return &eventkit.RecurrenceEnd{EndDate: end.EndDate, OccurrenceCount: end.OccurrenceCount}
}

func fromEventKitRecurrenceEnd(end *eventkit.RecurrenceEnd) *reminder.RecurrenceEnd {
	if end == nil {
		return nil
	}
	return &reminder.RecurrenceEnd{EndDate: end.EndDate, OccurrenceCount: end.OccurrenceCount}
}

// recurrenceRulesWithEnd returns the reminder's current EventKit recurrence
// rules with only their end replaced. Working on the raw rules (instead of a
// domain round-trip) keeps fields rem doesn't model, such as months of the
// year or set positions set in Reminders.app.
func (s *ReminderService) recurrenceRulesWithEnd(id string, end *reminder.RecurrenceEnd) ([]eventkit.RecurrenceRule, error) {
	current, err := s.client.Reminder(id)
	if err != nil {
		return nil, fmt.Errorf("reading recurrence of reminder %s: %w", id, err)
	}
	if len(current.RecurrenceRules) == 0 {
		return nil, fmt.Errorf("reminder does not repeat — set --repeat to add a recurrence")
	}
	rules := make([]eventkit.RecurrenceRule, len(current.RecurrenceRules))
	for i, rule := range current.RecurrenceRules {
		rule.End = toEventKitRecurrenceEnd(end)
		rules[i] = rule
	}
	return rules, nil
}

// fromEventKitReminder converts a go-eventkit Reminder to an internal Reminder.
func fromEventKitReminder(r *reminders.Reminder) *reminder.Reminder {
	result := &reminder.Reminder{
		ID:               r.ID,
		Name:             r.Title,
		Body:             r.Notes,
		ListName:         r.List,
		DueDate:          r.DueDate,
		AllDay:           r.DueDateAllDay,
		RemindMeDate:     r.RemindMeDate,
		CompletionDate:   r.CompletionDate,
		CreationDate:     r.CreatedAt,
		ModificationDate: r.ModifiedAt,
		Priority:         reminder.Priority(r.Priority),
		Completed:        r.Completed,
		Flagged:          r.Flagged,
		URL:              r.URL,
		Tags:             append([]string(nil), r.Tags...),
		ParentID:         r.ParentID,
		Recurring:        r.Recurring,
		HasAlarms:        r.HasAlarms,
	}

	// Map recurrence rules
	for _, rule := range r.RecurrenceRules {
		rr := reminder.RecurrenceRule{
			Frequency:   reminder.RecurrenceFrequency(rule.Frequency),
			Interval:    rule.Interval,
			DaysOfMonth: rule.DaysOfTheMonth,
			End:         fromEventKitRecurrenceEnd(rule.End),
		}
		for _, dow := range rule.DaysOfTheWeek {
			rr.DaysOfWeek = append(rr.DaysOfWeek, dow.DayOfTheWeek.String())
			rr.DaysOfWeekNums = append(rr.DaysOfWeekNums, int(dow.DayOfTheWeek))
		}
		result.RecurrenceRules = append(result.RecurrenceRules, rr)
	}

	// Map alarms
	for _, a := range r.Alarms {
		alarm := reminder.Alarm{
			AbsoluteDate:   a.AbsoluteDate,
			RelativeOffset: a.RelativeOffset,
		}
		if a.Location != nil {
			alarm.Location = &reminder.AlarmLocation{
				Title:     a.Location.Title,
				Latitude:  a.Location.Latitude,
				Longitude: a.Location.Longitude,
				Radius:    a.Location.Radius,
				Proximity: string(a.Proximity),
			}
		}
		result.Alarms = append(result.Alarms, alarm)
	}

	// For backwards compatibility: if URL is empty but notes contain a URL, extract it
	if result.URL == "" && result.Body != "" {
		result.URL = extractURL(result.Body)
	}

	return result
}
