package commands

import (
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/BRO3886/rem/internal/reminder"
	"github.com/charmbracelet/huh"
	"github.com/spf13/cobra"
)

var (
	updateTitle          string
	updateNotes          string
	updateDue            string
	updateAllDay         bool
	updatePriority       string
	updateURL            string
	updateFlagged        bool
	updateAddTagsBulk    string
	updateRemoveTagsBulk string
	updateList           string
	updateParent         string
	updateRemindMe       string
	updateRepeat         string
	updateRepeatUntil    string
	updateRepeatCount    int
	updateInteractive    bool
	updateForce          bool
	updateLocation       string
	updateRadius         float64
	updateOnArrive       bool
	updateOnLeave        bool
)

var updateCmd = &cobra.Command{
	Use:     "update [id]",
	Aliases: []string{"edit"},
	Short:   "Update an existing reminder",
	Long:    `Update properties of an existing reminder by its ID.`,
	Example: `  rem update abc12345 --due "next monday"
  rem update abc12345 --due 2026-03-01        # all-day
  rem update abc12345 --all-day               # make the current due date all-day
  rem update abc12345 --notes "Updated notes" --priority medium
  rem edit abc12345 --title "New title"
  rem update abc12345 --list "Work"
  rem update abc12345 --parent def67890        # make it a subtask of def67890
  rem update abc12345 --parent none            # make it top-level again
  rem update abc12345 --remind-me 15m
  rem update abc12345 --repeat "weekly on mon,fri"
  rem update abc12345 --repeat none
  rem update abc12345 --repeat-until "2026-10-10"
  rem update abc12345 --repeat-count 7
  rem update abc12345 --repeat-until none
  rem update abc12345 --location "37.3318,-122.0312" --on-leave
  rem update abc12345 --location none
  rem update -i
  rem update -i abc12345`,
	Args: func(cmd *cobra.Command, args []string) error {
		if updateInteractive {
			return cobra.RangeArgs(0, 1)(cmd, args)
		}
		return cobra.ExactArgs(1)(cmd, args)
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		if updateInteractive {
			var id string
			if len(args) > 0 {
				id = args[0]
			}
			return runUpdateInteractive(id)
		}

		id := args[0]

		r, err := findReminderByID(id)
		if err != nil {
			return err
		}

		updates := make(map[string]any)

		if cmd.Flags().Changed("title") {
			updates["name"] = updateTitle
		}
		if cmd.Flags().Changed("notes") {
			updates["body"] = updateNotes
		}
		if cmd.Flags().Changed("url") {
			updates["url"] = updateURL
		}
		if cmd.Flags().Changed("due") {
			if updateDue == "" || updateDue == "none" {
				if updateAllDay {
					return fmt.Errorf("--all-day can't be used when clearing the due date")
				}
				updates["due_date"] = nil
			} else {
				// An all-day reminder stays all-day unless the new value
				// has a time of day.
				t, allDay, err := parseDue(updateDue, updateAllDay, r.AllDay)
				if err != nil {
					return fmt.Errorf("invalid due date: %w", err)
				}
				updates["due_date"] = t
				updates["due_all_day"] = allDay
			}
		} else if updateAllDay {
			if r.DueDate == nil {
				return fmt.Errorf("--all-day needs a due date: pass --due too")
			}
			d := r.DueDate.Local()
			updates["due_date"] = time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.Local)
			updates["due_all_day"] = true
		}
		if cmd.Flags().Changed("priority") {
			updates["priority"] = reminder.ParsePriority(updatePriority)
		}
		if cmd.Flags().Changed("flagged") {
			updates["flagged"] = updateFlagged
		}
		titleTags := []string(nil)
		if cmd.Flags().Changed("title") {
			titleTags = tagsFromTitle(updateTitle)
		}
		if len(titleTags) > 0 || updateAddTagsBulk != "" || updateRemoveTagsBulk != "" {
			updates["tags"] = mergeTagUpdates(r.Tags, titleTags, updateAddTagsBulk, updateRemoveTagsBulk)
		}
		if cmd.Flags().Changed("list") {
			updates["list"] = updateList
		}
		if cmd.Flags().Changed("parent") {
			// A move into or out of a shared list copies the reminder to a
			// new ID, so the two don't combine in one update.
			if cmd.Flags().Changed("list") {
				return fmt.Errorf("--parent can't be combined with --list: move the reminder first, then set its parent")
			}
			parentID, err := resolveParentID(updateParent, r, findReminderByID)
			if err != nil {
				return err
			}
			updates["parent_id"] = parentID // unchanged is a no-op
		}
		// --remind-me replaces only time alarms; --location replaces only
		// location alarms. Each preserves the other kind.
		remindChanged := cmd.Flags().Changed("remind-me")
		locationChanged := cmd.Flags().Changed("location")
		if !locationChanged && (cmd.Flags().Changed("radius") || cmd.Flags().Changed("on-arrive") || cmd.Flags().Changed("on-leave")) {
			return fmt.Errorf("--radius, --on-arrive, and --on-leave require --location")
		}
		if remindChanged || locationChanged {
			timeAlarms, locationAlarms := splitAlarmsByTrigger(r.Alarms)
			if remindChanged {
				if updateRemindMe == "" || updateRemindMe == "none" {
					timeAlarms = nil
				} else {
					alarm, err := parseAlarm(updateRemindMe)
					if err != nil {
						return err
					}
					timeAlarms = []reminder.Alarm{alarm}
				}
			}
			if locationChanged {
				if updateLocation == "" || updateLocation == "none" {
					locationAlarms = nil
				} else {
					locAlarm, err := parseLocationAlarm(updateLocation, updateRadius, updateOnArrive, updateOnLeave)
					if err != nil {
						return err
					}
					locationAlarms = []reminder.Alarm{locAlarm}
				}
			}
			combined := append(timeAlarms, locationAlarms...)
			if len(combined) == 0 {
				updates["alarms"] = nil
			} else {
				updates["alarms"] = combined
			}
		}
		// --repeat replaces the whole rule (with the end flags applied to it);
		// the end flags alone change only the end of the existing rule.
		repeatEndChanged := recurrenceEndChanged(cmd)
		if cmd.Flags().Changed("repeat") {
			if updateRepeat == "" || updateRepeat == "none" {
				if repeatEndChanged {
					return fmt.Errorf("--repeat-until and --repeat-count cannot be combined with --repeat none")
				}
				updates["recurrence"] = nil
			} else {
				rule, err := parseRecurrence(updateRepeat)
				if err != nil {
					return err
				}
				rule.End, err = recurrenceEndFromFlags(cmd, updateRepeatUntil, updateRepeatCount)
				if err != nil {
					return err
				}
				updates["recurrence"] = []reminder.RecurrenceRule{rule}
			}
		} else if repeatEndChanged {
			end, err := recurrenceEndFromFlags(cmd, updateRepeatUntil, updateRepeatCount)
			if err != nil {
				return err
			}
			updates["recurrence_end"] = end
		}

		if !remindChanged {
			dropAlarmsForAllDay(r, updates)
		}

		if len(updates) == 0 {
			return fmt.Errorf("no updates specified")
		}

		if err := confirmSharedMove(r.ID, updates, updateForce); err != nil {
			return err
		}

		err = reminderSvc.UpdateReminder(r.ID, updates)
		if err != nil {
			return err
		}

		fmt.Printf("Updated reminder: %s\n", r.Name)
		return nil
	},
}

func init() {
	updateCmd.Flags().StringVarP(&updateTitle, "title", "t", "", "New title")
	updateCmd.Flags().StringVarP(&updateNotes, "notes", "n", "", "New notes/body")
	updateCmd.Flags().StringVarP(&updateDue, "due", "d", "", "New due date (use 'none' to clear); a date without a time ('2026-02-15') is all-day")
	updateCmd.Flags().BoolVar(&updateAllDay, "all-day", false, "Make the due date all-day (no time of day); alone, converts the current due date")
	updateCmd.Flags().StringVarP(&updatePriority, "priority", "p", "", "New priority: high, medium, low, none")
	updateCmd.Flags().StringVarP(&updateURL, "url", "u", "", "New URL")
	updateCmd.Flags().BoolVar(&updateFlagged, "flagged", false, "Set flagged state (use rem unflag to clear)")
	updateCmd.Flags().StringVar(&updateAddTagsBulk, "add-tags", "", "Add comma-separated native tags")
	updateCmd.Flags().StringVar(&updateRemoveTagsBulk, "remove-tags", "", "Remove comma-separated native tags")
	updateCmd.Flags().StringVarP(&updateList, "list", "l", "", "Move reminder to a different list")
	updateCmd.Flags().StringVar(&updateParent, "parent", "", "Make it a subtask of this reminder (ID or prefix, same list); 'none' to make it top-level")
	updateCmd.Flags().StringVarP(&updateRemindMe, "remind-me", "r", "", "Set alarm: duration before due (15m, 1h, 2d), 'none' to clear")
	updateCmd.Flags().StringVar(&updateLocation, "location", "", "Geofence trigger coordinates: \"lat,lng\", 'none' to clear")
	updateCmd.Flags().Float64Var(&updateRadius, "radius", 0, "Geofence radius in meters (default: system minimum)")
	updateCmd.Flags().BoolVar(&updateOnArrive, "on-arrive", false, "Fire the location alarm on arrival (default with --location)")
	updateCmd.Flags().BoolVar(&updateOnLeave, "on-leave", false, "Fire the location alarm on departure")
	updateCmd.Flags().StringVar(&updateRepeat, "repeat", "", "Set recurrence: daily, weekly, 'weekly on mon,wed,fri', 'none' to clear")
	updateCmd.Flags().StringVar(&updateRepeatUntil, "repeat-until", "", "Stop repeating after this date, inclusive; 'none' to repeat forever")
	updateCmd.Flags().IntVar(&updateRepeatCount, "repeat-count", 0, "Stop repeating after this many occurrences")
	updateCmd.MarkFlagsMutuallyExclusive("repeat-until", "repeat-count")
	updateCmd.Flags().BoolVarP(&updateInteractive, "interactive", "i", false, "Update interactively")
	updateCmd.Flags().BoolVarP(&updateForce, "force", "f", false, "Skip the shared-list move confirmation")
	updateCmd.Flags().BoolVarP(&updateForce, "yes", "y", false, "Skip the shared-list move confirmation (alias for --force)")

	rootCmd.AddCommand(updateCmd)
}

// resolveParentID turns a --parent value into the parent's full ID, or ""
// for "none". Lookup errors (not found, ambiguous prefix) pass through, so a
// prefix never resolves to a guess.
func resolveParentID(value string, child *reminder.Reminder, lookup func(string) (*reminder.Reminder, error)) (string, error) {
	if value == "" || value == "none" {
		return "", nil
	}
	parent, err := lookup(value)
	if err != nil {
		return "", fmt.Errorf("parent: %w", err)
	}
	if parent.ID == child.ID {
		return "", fmt.Errorf("a reminder can't be its own parent")
	}
	return parent.ID, nil
}

// dropAlarmsForAllDay removes "at the due time" alarms when the updates turn
// a timed due into an all-day one: with no time of day, the alarm would fire
// at midnight. Callers skip it when --remind-me sets the alarms explicitly.
func dropAlarmsForAllDay(r *reminder.Reminder, updates map[string]any) {
	if allDay, _ := updates["due_all_day"].(bool); !allDay || r.AllDay || r.DueDate == nil {
		return
	}
	current := r.Alarms
	if v, ok := updates["alarms"]; ok {
		current, _ = v.([]reminder.Alarm) // nil means all alarms are being cleared
	}
	kept, dropped := dropDueTimeAlarms(current)
	if !dropped {
		return
	}
	if len(kept) == 0 {
		updates["alarms"] = nil
	} else {
		updates["alarms"] = kept
	}
	fmt.Fprintln(os.Stderr, "Note: removed the alarm at the due time, since an all-day due has no time. Use --remind-me to set one.")
}

// confirmSharedMove prompts before a move that involves a shared list, where
// rem performs the move as copy + delete and the reminder gets a new ID.
// errUserAborted-style cancels return an error so the update does not run.
func confirmSharedMove(id string, updates map[string]any, force bool) error {
	target, ok := updates["list"].(string)
	if !ok || force {
		return nil
	}
	sharedList, crosses := reminderSvc.MoveCrossesSharedList(id, target)
	if !crosses {
		return nil
	}
	if !isTTY() {
		return fmt.Errorf("'%s' is a shared list: the move will copy the reminder and delete the original (new ID); pass --force/-f (or --yes/-y) to proceed non-interactively", sharedList)
	}
	confirmed, err := huhConfirm(fmt.Sprintf(
		"'%s' is a shared list — macOS cannot truly move across it, so rem will copy the reminder and delete the original (it gets a new ID). Continue?",
		sharedList))
	if err != nil {
		return err
	}
	if !confirmed {
		return fmt.Errorf("move cancelled")
	}
	return nil
}

// runUpdateInteractive runs the interactive update form.
func runUpdateInteractive(idArg string) error {
	if err := requireInteractive(); err != nil {
		return err
	}

	var r *reminder.Reminder

	if idArg != "" {
		var err error
		r, err = findReminderByID(idArg)
		if err != nil {
			return err
		}
	} else {
		// Pick a reminder interactively
		incomplete := false
		reminders, err := reminderSvc.ListReminders(&reminder.ListFilter{
			Completed: &incomplete,
		})
		if err != nil {
			return err
		}

		selectedID, err := reminderSelect("Select reminder to update", reminders)
		if err != nil {
			return err
		}
		if selectedID == "" {
			return nil // cancelled
		}

		r, err = reminderSvc.GetReminder(selectedID)
		if err != nil {
			return err
		}
	}

	// Pre-populate form values from current reminder
	name := r.Name
	notes := r.Body
	url := r.URL
	tagsStr := strings.Join(r.Tags, ", ")
	dueStr := ""
	if r.DueDate != nil {
		dueStr = r.DueDate.Local().Format("Jan 02, 2006 3:04 PM")
	}
	priorityStr := r.Priority.String()
	flaggedStr := "no"
	if r.Flagged {
		flaggedStr = "yes"
	}

	// Get lists for the select
	lists, err := listSvc.GetLists()
	if err != nil {
		return err
	}

	listOptions := make([]huh.Option[string], len(lists))
	for i, l := range lists {
		listOptions[i] = huh.NewOption(l.Name, l.Name)
	}
	listName := r.ListName

	priorityOptions := []huh.Option[string]{
		huh.NewOption("None", "none"),
		huh.NewOption("Low", "low"),
		huh.NewOption("Medium", "medium"),
		huh.NewOption("High", "high"),
	}

	flaggedOptions := []huh.Option[string]{
		huh.NewOption("No", "no"),
		huh.NewOption("Yes", "yes"),
	}

	dueDescription := "e.g., 'tomorrow', 'next friday at 2pm', 'none' to clear"
	if r.DueDate != nil {
		dueDescription = fmt.Sprintf("Current: %s — enter new date, 'none' to clear, or leave as-is", r.DueDate.Local().Format("Jan 02, 2006 3:04 PM"))
	}

	form := huh.NewForm(
		huh.NewGroup(
			huh.NewInput().
				Title("Title").
				Value(&name).
				Validate(func(s string) error {
					if s == "" {
						return fmt.Errorf("title is required")
					}
					return nil
				}),
			huh.NewSelect[string]().
				Title("List").
				Options(listOptions...).
				Value(&listName),
			huh.NewInput().
				Title("Notes").
				Value(&notes),
			huh.NewInput().
				Title("Due date").
				Description(dueDescription).
				Value(&dueStr),
			huh.NewSelect[string]().
				Title("Priority").
				Options(priorityOptions...).
				Value(&priorityStr),
			huh.NewInput().
				Title("URL").
				Value(&url),
			huh.NewInput().
				Title("Tags").
				Description("Comma-separated; clear to remove all tags").
				Value(&tagsStr),
			huh.NewSelect[string]().
				Title("Flagged").
				Options(flaggedOptions...).
				Value(&flaggedStr),
		),
	).WithTheme(huhTheme())

	if err := form.Run(); err != nil {
		if err == huh.ErrUserAborted {
			fmt.Println("Cancelled.")
			return nil
		}
		return err
	}

	// Build updates map by comparing with original values
	updates := make(map[string]any)

	if name != r.Name {
		updates["name"] = name
	}
	if notes != r.Body {
		updates["body"] = notes
	}
	if url != r.URL {
		updates["url"] = url
	}
	if listName != r.ListName {
		updates["list"] = listName
	}
	if priorityStr != r.Priority.String() {
		updates["priority"] = reminder.ParsePriority(priorityStr)
	}
	if tagsStr != strings.Join(r.Tags, ", ") {
		updates["tags"] = mergeTags(nil, append(tagsFromTitle(name), parseTagList(tagsStr)...), nil)
	} else if name != r.Name {
		titleTagsFromName := tagsFromTitle(name)
		if len(titleTagsFromName) > 0 {
			updates["tags"] = mergeTags(r.Tags, titleTagsFromName, nil)
		}
	}

	// Handle due date changes
	newFlagged := flaggedStr == "yes"
	origDueStr := ""
	if r.DueDate != nil {
		origDueStr = r.DueDate.Local().Format("Jan 02, 2006 3:04 PM")
	}
	if dueStr != origDueStr {
		if dueStr == "" || dueStr == "none" {
			updates["due_date"] = nil
		} else {
			t, allDay, err := parseDue(dueStr, false, r.AllDay)
			if err != nil {
				return fmt.Errorf("invalid due date: %w", err)
			}
			updates["due_date"] = t
			updates["due_all_day"] = allDay
		}
	}

	dropAlarmsForAllDay(r, updates)

	if newFlagged != r.Flagged {
		updates["flagged"] = newFlagged
	}

	if len(updates) == 0 {
		fmt.Println("No changes made.")
		return nil
	}

	if err := confirmSharedMove(r.ID, updates, false); err != nil {
		return err
	}

	if err := reminderSvc.UpdateReminder(r.ID, updates); err != nil {
		return err
	}

	fmt.Printf("Updated reminder: %s\n", name)
	return nil
}
