package commands

import (
	"fmt"
	"os"
	"strings"

	"github.com/BRO3886/rem/internal/reminder"
	"github.com/BRO3886/rem/internal/ui"
	"github.com/spf13/cobra"
)

var (
	addList        string
	addDue         string
	addAllDay      bool
	addPriority    string
	addNotes       string
	addURL         string
	addFlagged     bool
	addTags        string
	addRemindMe    string
	addRepeat      string
	addRepeatUntil string
	addRepeatCount int
	addInteractive bool
	addSilent      bool
	addLocation    string
	addRadius      float64
	addOnArrive    bool
	addOnLeave     bool
)

var addCmd = &cobra.Command{
	Use:     "add [title]",
	Aliases: []string{"create", "new"},
	Short:   "Create a new reminder",
	Long:    `Create a new reminder with optional properties like due date, priority, notes, and URL.`,
	Example: `  rem add "Buy groceries" --list Personal --due tomorrow --priority high
  rem add "Review PR" --due "next friday at 2pm" --url https://github.com/org/repo/pull/123
  rem add "Call dentist" --due "in 2 days" --notes "Ask about cleaning"
  rem add "Meeting" --due "tomorrow at 10am" --remind-me 15m
  rem add "Pay rent" --due 2026-03-01                  # all-day
  rem add "Pack" --due friday --all-day
  rem add "Standup" --due "monday 9am" --repeat "weekly on mon,wed,fri"
  rem add "Ointment" --due "tomorrow 11am" --repeat daily --repeat-until "2026-10-10"
  rem add "Pills" --due "tomorrow 9am" --repeat daily --repeat-count 7
  rem add "Buy milk" --location "37.3318,-122.0312" --radius 200
  rem add "Take out trash" --location "37.3318,-122.0312" --on-leave
  rem add -i  # Interactive mode`,
	RunE: func(cmd *cobra.Command, args []string) error {
		if addInteractive {
			return runAddInteractive()
		}

		if len(args) == 0 {
			return fmt.Errorf("reminder title is required (or use -i for interactive mode)")
		}

		r := &reminder.Reminder{
			Name:     args[0],
			Body:     addNotes,
			ListName: addList,
			URL:      addURL,
			Flagged:  addFlagged,
			Tags:     mergeTagInputs(tagsFromTitle(args[0]), addTags),
			Priority: reminder.ParsePriority(addPriority),
		}

		if addAllDay && addDue == "" {
			return fmt.Errorf("--all-day needs a due date: pass --due too")
		}
		if addDue != "" {
			dueDate, allDay, err := parseDue(addDue, addAllDay, false)
			if err != nil {
				return fmt.Errorf("invalid due date: %w", err)
			}
			r.DueDate = &dueDate
			r.AllDay = allDay
		}

		// An all-day due has no time to alarm at, so it gets no default alarm
		// (Reminders.app does the same).
		alarms, err := buildAlarms(r.DueDate != nil && !r.AllDay, addRemindMe, addSilent)
		if err != nil {
			return err
		}
		r.Alarms = alarms

		if addLocation == "" && (addRadius != 0 || addOnArrive || addOnLeave) {
			return fmt.Errorf("--radius, --on-arrive, and --on-leave require --location")
		}
		if addLocation != "" {
			locAlarm, err := parseLocationAlarm(addLocation, addRadius, addOnArrive, addOnLeave)
			if err != nil {
				return err
			}
			r.Alarms = append(r.Alarms, locAlarm)
		}

		if addRepeat == "" && recurrenceEndChanged(cmd) {
			return fmt.Errorf("--repeat-until and --repeat-count require --repeat")
		}
		if addRepeat != "" {
			rule, err := parseRecurrence(addRepeat)
			if err != nil {
				return err
			}
			rule.End, err = recurrenceEndFromFlags(cmd, addRepeatUntil, addRepeatCount)
			if err != nil {
				return err
			}
			r.RecurrenceRules = []reminder.RecurrenceRule{rule}
		}

		id, err := reminderSvc.CreateReminder(r)
		if err != nil {
			return err
		}

		format := ui.ParseOutputFormat(outputFormat)
		if format == ui.FormatJSON {
			fmt.Fprintf(os.Stdout, `{"id": "%s", "name": "%s"}`+"\n", id, r.Name)
		} else {
			fmt.Fprintf(os.Stdout, "Created reminder: %s (ID: %s)\n", r.Name, shortIDStr(id))
		}

		return nil
	},
}

func init() {
	addCmd.Flags().StringVarP(&addList, "list", "l", "", "Reminder list name (default: system default list)")
	addCmd.Flags().StringVarP(&addDue, "due", "d", "", "Due date (e.g., 'tomorrow', 'next friday at 2pm', '2026-02-15'); a date without a time ('2026-02-15') is all-day")
	addCmd.Flags().BoolVar(&addAllDay, "all-day", false, "Make the due date all-day (no time of day), e.g. --due tomorrow --all-day")
	addCmd.Flags().StringVarP(&addPriority, "priority", "p", "", "Priority: high, medium, low, or none")
	addCmd.Flags().StringVarP(&addNotes, "notes", "n", "", "Notes/body for the reminder")
	addCmd.Flags().StringVarP(&addURL, "url", "u", "", "URL to attach to the reminder")
	addCmd.Flags().BoolVarP(&addFlagged, "flagged", "F", false, "Flag the reminder")
	addCmd.Flags().StringVarP(&addTags, "tags", "t", "", "Comma-separated native tags")
	addCmd.Flags().StringVarP(&addRemindMe, "remind-me", "r", "", "Set alarm: duration before due (15m, 1h, 2d) or absolute time")
	addCmd.Flags().StringVar(&addRepeat, "repeat", "", "Set recurrence: daily, weekly, 'weekly on mon,wed,fri', monthly, yearly")
	addCmd.Flags().StringVar(&addRepeatUntil, "repeat-until", "", "Stop repeating after this date, inclusive (e.g., '2026-10-10', 'next friday')")
	addCmd.Flags().IntVar(&addRepeatCount, "repeat-count", 0, "Stop repeating after this many occurrences")
	addCmd.MarkFlagsMutuallyExclusive("repeat-until", "repeat-count")
	addCmd.Flags().BoolVar(&addSilent, "silent", false, "Don't auto-attach an alarm when --due is set")
	addCmd.Flags().StringVar(&addLocation, "location", "", "Geofence trigger coordinates: \"lat,lng\" (e.g. \"37.3318,-122.0312\")")
	addCmd.Flags().Float64Var(&addRadius, "radius", 0, "Geofence radius in meters (default: system minimum)")
	addCmd.Flags().BoolVar(&addOnArrive, "on-arrive", false, "Fire the location alarm on arrival (default with --location)")
	addCmd.Flags().BoolVar(&addOnLeave, "on-leave", false, "Fire the location alarm on departure")
	addCmd.Flags().BoolVarP(&addInteractive, "interactive", "i", false, "Create reminder interactively")

	rootCmd.AddCommand(addCmd)
}

func shortIDStr(id string) string {
	s := strings.TrimPrefix(id, "x-apple-reminder://")
	if len(s) > 8 {
		return s[:8]
	}
	return s
}
