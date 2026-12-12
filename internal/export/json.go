package export

import (
	"encoding/json"
	"fmt"
	"io"
	"time"

	"github.com/BRO3886/rem/internal/reminder"
)

// JSONAlarm is the JSON-serializable representation of an alarm.
type JSONAlarm struct {
	AbsoluteDate   *string       `json:"absolute_date,omitempty"`
	RelativeOffset string        `json:"relative_offset,omitempty"` // e.g., "-15m0s"
	Location       *JSONLocation `json:"location,omitempty"`
	Description    string        `json:"description"` // human-readable
}

// JSONLocation is the JSON-serializable representation of a geofence trigger.
type JSONLocation struct {
	Title     string  `json:"title,omitempty"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
	Radius    float64 `json:"radius,omitempty"`    // meters; 0 = system default
	Proximity string  `json:"proximity,omitempty"` // "enter" or "leave"
}

// JSONRecurrenceRule is the JSON-serializable representation of a recurrence rule.
type JSONRecurrenceRule struct {
	Description string   `json:"description"` // human-readable
	Frequency   string   `json:"frequency"`   // daily, weekly, monthly, yearly
	Interval    int      `json:"interval"`
	DaysOfWeek  []string `json:"days_of_week,omitempty"`
	EndDate     *string  `json:"end_date,omitempty"`
	EndCount    int      `json:"end_count,omitempty"`
}

// JSONReminder is the JSON-serializable representation of a reminder.
type JSONReminder struct {
	ID               string               `json:"id"`
	Name             string               `json:"name"`
	Body             string               `json:"body,omitempty"`
	ListName         string               `json:"list_name"`
	DueDate          *string              `json:"due_date,omitempty"`
	DueAllDay        bool                 `json:"due_all_day,omitempty"` // due_date has no time of day
	RemindMeDate     *string              `json:"remind_me_date,omitempty"`
	CompletionDate   *string              `json:"completion_date,omitempty"`
	CreationDate     *string              `json:"creation_date,omitempty"`
	ModificationDate *string              `json:"modification_date,omitempty"`
	Priority         int                  `json:"priority"`
	PriorityLabel    string               `json:"priority_label"`
	Flagged          bool                 `json:"flagged"`
	Completed        bool                 `json:"completed"`
	URL              string               `json:"url,omitempty"`
	Tags             []string             `json:"tags,omitempty"`
	ParentID         string               `json:"parent_id,omitempty"` // export only: import creates new IDs
	Recurring        bool                 `json:"recurring,omitempty"`
	RecurrenceRules  []JSONRecurrenceRule `json:"recurrence_rules,omitempty"`
	Alarms           []JSONAlarm          `json:"alarms"`
}

const timeFormat = "2006-01-02T15:04:05"

func formatTimePtr(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Local().Format(timeFormat)
	return &s
}

func frequencyString(f reminder.RecurrenceFrequency) string {
	switch f {
	case reminder.FrequencyDaily:
		return "daily"
	case reminder.FrequencyWeekly:
		return "weekly"
	case reminder.FrequencyMonthly:
		return "monthly"
	case reminder.FrequencyYearly:
		return "yearly"
	default:
		return "unknown"
	}
}

// ToJSON converts a reminder to its JSON representation.
func ToJSON(r *reminder.Reminder) JSONReminder {
	jr := JSONReminder{
		ID:               r.ID,
		Name:             r.Name,
		Body:             r.Body,
		ListName:         r.ListName,
		DueDate:          formatTimePtr(r.DueDate),
		DueAllDay:        r.AllDay && r.DueDate != nil,
		RemindMeDate:     formatTimePtr(r.RemindMeDate),
		CompletionDate:   formatTimePtr(r.CompletionDate),
		CreationDate:     formatTimePtr(r.CreationDate),
		ModificationDate: formatTimePtr(r.ModificationDate),
		Priority:         int(r.Priority),
		PriorityLabel:    r.Priority.String(),
		Flagged:          r.Flagged,
		Completed:        r.Completed,
		URL:              r.URL,
		Tags:             r.Tags,
		ParentID:         r.ParentID,
		Recurring:        r.Recurring,
		Alarms:           []JSONAlarm{},
	}

	for _, rule := range r.RecurrenceRules {
		jrr := JSONRecurrenceRule{
			Description: rule.String(),
			Frequency:   frequencyString(rule.Frequency),
			Interval:    rule.Interval,
			DaysOfWeek:  rule.DaysOfWeek,
		}
		if rule.End != nil {
			jrr.EndDate = formatTimePtr(rule.End.EndDate)
			jrr.EndCount = rule.End.OccurrenceCount
		}
		jr.RecurrenceRules = append(jr.RecurrenceRules, jrr)
	}

	for _, a := range r.Alarms {
		ja := JSONAlarm{
			Description: a.String(),
		}
		switch {
		case a.Location != nil:
			ja.Location = &JSONLocation{
				Title:     a.Location.Title,
				Latitude:  a.Location.Latitude,
				Longitude: a.Location.Longitude,
				Radius:    a.Location.Radius,
				Proximity: a.Location.Proximity,
			}
		case a.AbsoluteDate != nil:
			ja.AbsoluteDate = formatTimePtr(a.AbsoluteDate)
		default:
			ja.RelativeOffset = a.RelativeOffset.String()
		}
		jr.Alarms = append(jr.Alarms, ja)
	}

	return jr
}

// ExportJSON writes reminders as JSON to the writer.
func ExportJSON(w io.Writer, reminders []*reminder.Reminder) error {
	jsonReminders := make([]JSONReminder, 0, len(reminders))
	for _, r := range reminders {
		jsonReminders = append(jsonReminders, ToJSON(r))
	}

	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	return encoder.Encode(jsonReminders)
}

// ImportJSON reads reminders from a JSON reader.
func ImportJSON(r io.Reader) ([]*reminder.Reminder, error) {
	var jsonReminders []JSONReminder
	decoder := json.NewDecoder(r)
	if err := decoder.Decode(&jsonReminders); err != nil {
		return nil, fmt.Errorf("failed to parse JSON: %w", err)
	}

	reminders := make([]*reminder.Reminder, 0, len(jsonReminders))
	for _, jr := range jsonReminders {
		rem := &reminder.Reminder{
			Name:      jr.Name,
			Body:      jr.Body,
			ListName:  jr.ListName,
			Priority:  reminder.Priority(jr.Priority),
			Flagged:   jr.Flagged,
			Completed: jr.Completed,
			URL:       jr.URL,
			Tags:      jr.Tags,
		}

		if jr.DueDate != nil {
			t, err := time.ParseInLocation(timeFormat, *jr.DueDate, time.Now().Location())
			if err == nil {
				rem.DueDate = &t
				rem.AllDay = jr.DueAllDay
			}
		}
		if jr.RemindMeDate != nil {
			t, err := time.ParseInLocation(timeFormat, *jr.RemindMeDate, time.Now().Location())
			if err == nil {
				rem.RemindMeDate = &t
			}
		}

		for _, ja := range jr.Alarms {
			a := reminder.Alarm{}
			if ja.Location != nil {
				a.Location = &reminder.AlarmLocation{
					Title:     ja.Location.Title,
					Latitude:  ja.Location.Latitude,
					Longitude: ja.Location.Longitude,
					Radius:    ja.Location.Radius,
					Proximity: ja.Location.Proximity,
				}
			} else if ja.AbsoluteDate != nil {
				t, err := time.ParseInLocation(timeFormat, *ja.AbsoluteDate, time.Now().Location())
				if err == nil {
					a.AbsoluteDate = &t
				}
			} else if ja.RelativeOffset != "" {
				d, err := time.ParseDuration(ja.RelativeOffset)
				if err == nil {
					a.RelativeOffset = d
				}
			}
			rem.Alarms = append(rem.Alarms, a)
		}

		reminders = append(reminders, rem)
	}

	return reminders, nil
}
