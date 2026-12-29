package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/timestripe/timestripe-cli/internal/api"
	"github.com/timestripe/timestripe-cli/internal/dates"
	"github.com/timestripe/timestripe-cli/internal/output"
	"github.com/timestripe/timestripe-cli/internal/pagination"
)

func newGoalsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "goals",
		Aliases: []string{"goal", "tasks", "task", "todos", "todo", "items", "item"},
		Short:   "Manage goals (also: tasks, todos, items)",
	}
	cmd.AddCommand(
		newGoalsListCmd(),
		newGoalsGetCmd(),
		newGoalsCreateCmd(),
		newGoalsUpdateCmd(),
		newGoalsDeleteCmd(),
		newGoalsAttachCmd(),
		nested(newDoneCmd()),
		nested(newReopenCmd()),
	)
	return cmd
}

func newGoalsListCmd() *cobra.Command {
	var (
		f                                                   listFlags
		assigneeID, boardID, bucketID, parentID, spaceID    string
		color, search, sort, dateFrom, dateTo, updatedSince string
		checked, open, done                                 bool
		horizon                                             []string
	)
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List goals",
		RunE: func(cmd *cobra.Command, args []string) error {
			// Validate before authenticating: a typo should cost no round trip.
			if err := validateEnumSlice(cmd, "horizon", horizon, enumHorizon); err != nil {
				return err
			}
			if err := validateEnum(cmd, "color", enumColor, false); err != nil {
				return err
			}
			if err := validateEnum(cmd, "sort", enumSortGoals, false); err != nil {
				return err
			}
			client, err := newAPIClient(cmd.Context())
			if err != nil {
				return err
			}
			df, err := dateFlag(cmd, "date-from", dateFrom)
			if err != nil {
				return err
			}
			dt, err := dateFlag(cmd, "date-to", dateTo)
			if err != nil {
				return err
			}
			us, err := timeFlag(cmd, "updated-since", updatedSince)
			if err != nil {
				return err
			}
			var horizons *[]api.GoalsListParamsHorizon
			if cmd.Flags().Changed("horizon") {
				hs := make([]api.GoalsListParamsHorizon, len(horizon))
				for i, h := range horizon {
					hs[i] = api.GoalsListParamsHorizon(h)
				}
				horizons = &hs
			}
			var colorPtr *api.GoalsListParamsColor
			if cmd.Flags().Changed("color") {
				c := api.GoalsListParamsColor(color)
				colorPtr = &c
			}
			var sortPtr *api.GoalsListParamsSort
			if cmd.Flags().Changed("sort") {
				s := api.GoalsListParamsSort(sort)
				sortPtr = &s
			}
			env, err := pagination.Fetch[api.Goal](cmd.Context(), func(ctx context.Context, limit, offset int) (*pagination.Page[api.Goal], error) {
				p := &api.GoalsListParams{
					Limit:        &limit,
					Offset:       &offset,
					Fields:       fieldsParam(cmd),
					AssigneeId:   strFlag(cmd, "assignee-id", assigneeID),
					BoardId:      strFlag(cmd, "board-id", boardID),
					BucketId:     strFlag(cmd, "bucket-id", bucketID),
					ParentId:     strFlag(cmd, "parent-id", parentID),
					SpaceId:      strFlag(cmd, "space-id", spaceID),
					Search:       strFlag(cmd, "search", search),
					Checked:      checkedFilter(cmd, checked, open, done),
					Color:        colorPtr,
					Sort:         sortPtr,
					Horizon:      horizons,
					DateFrom:     df,
					DateTo:       dt,
					UpdatedSince: us,
				}
				resp, err := client.GoalsListWithResponse(ctx, p)
				if err != nil {
					return nil, err
				}
				if resp.JSON200 == nil {
					return nil, apiError(resp.StatusCode(), resp.Body)
				}
				return &pagination.Page[api.Goal]{
					Count: resp.JSON200.Count, Next: resp.JSON200.Next, Previous: resp.JSON200.Previous,
					Results: resp.JSON200.Results,
				}, nil
			}, f.options())
			if err != nil {
				return err
			}
			return renderListOrFail(cmd, env, f.Offset, (&goalTabular{env.Items}).build())
		},
	}
	addListFlags(cmd, &f)
	cmd.Flags().StringVar(&assigneeID, "assignee-id", "", "filter by assignee ID (pass \"null\" for unassigned)")
	cmd.Flags().StringVar(&boardID, "board-id", "", "filter by board ID, across all of its buckets")
	cmd.Flags().StringVar(&bucketID, "bucket-id", "", "filter by bucket ID (pass \"null\" for no bucket)")
	cmd.Flags().StringVar(&parentID, "parent-id", "", "filter by parent goal ID (pass \"null\" for top-level)")
	cmd.Flags().StringVar(&spaceID, "space-id", "", "filter by space ID")
	cmd.Flags().StringVarP(&search, "search", "q", "", "case-insensitive search over name")
	cmd.Flags().BoolVar(&checked, "checked", false, `filter by checked state (note the "=": --checked=false)`)
	cmd.Flags().BoolVar(&open, "open", false, "only goals that are not checked")
	cmd.Flags().BoolVar(&done, "done", false, "only goals that are checked")
	cmd.MarkFlagsMutuallyExclusive("checked", "open")
	cmd.MarkFlagsMutuallyExclusive("checked", "done")
	cmd.MarkFlagsMutuallyExclusive("open", "done")
	cmd.Flags().StringVar(&color, "color", "", "filter by palette color (e.g. #ecce32)")
	cmd.Flags().StringSliceVarP(&horizon, "horizon", "H", nil, "filter by horizon (repeat for OR): day|week|month|quarter|year|decade|life")
	cmd.Flags().StringVar(&dateFrom, "date-from", "", "inclusive lower bound on due date (YYYY-MM-DD)")
	cmd.Flags().StringVar(&dateTo, "date-to", "", "inclusive upper bound on due date (YYYY-MM-DD)")
	cmd.Flags().StringVar(&updatedSince, "updated-since", "", "inclusive lower bound on modified_datetime (RFC3339)")
	cmd.Flags().StringVar(&sort, "sort", "", "sort order; prefix with - for descending (e.g. -modified_datetime)")
	completeEnum(cmd, "horizon", enumHorizon, false)
	completeEnum(cmd, "color", enumColor, false)
	completeEnum(cmd, "sort", enumSortGoals, false)
	return withFields[api.Goal](cmd)
}

// checkedFilter maps --open/--done/--checked onto the checked query param.
//
// --open and --done exist because `--checked false` is a trap: pflag needs
// `--checked=false`, and the bare form used to be silently misparsed.
func checkedFilter(cmd *cobra.Command, checked, open, done bool) *bool {
	switch {
	case open:
		f := false
		return &f
	case done:
		t := true
		return &t
	default:
		return boolFlag(cmd, "checked", checked)
	}
}

func newGoalsGetCmd() *cobra.Command {
	return withFields[api.Goal](&cobra.Command{
		Use:   "get <id>",
		Short: "Retrieve a goal by ID",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newAPIClient(cmd.Context())
			if err != nil {
				return err
			}
			resp, err := client.GoalsRetrieveWithResponse(cmd.Context(), args[0], &api.GoalsRetrieveParams{Fields: fieldsParam(cmd)})
			if err != nil {
				return err
			}
			if resp.JSON200 == nil {
				return apiError(resp.StatusCode(), resp.Body)
			}
			return renderOrFail(cmd, resp.JSON200, (&goalTabular{[]api.Goal{*resp.JSON200}}).build())
		},
	})
}

type goalFields struct {
	file, name                                            string
	spaceRef, bucketRef, assigneeRef, parentRef           string
	description, horizon, color, date, startTime, endTime string
	checked, public                                       bool
	attach                                                []string

	horizonSequenceNo, bucketSequenceNo   int
	subgoalSequenceNo, assigneeSequenceNo int
}

func addGoalFields(cmd *cobra.Command, f *goalFields) {
	cmd.Flags().StringVarP(&f.file, "file", "f", "", "JSON body file (or - for stdin); flags override its fields")
	cmd.Flags().StringVarP(&f.name, "name", "n", "", "goal name")
	cmd.Flags().StringVarP(&f.spaceRef, "space", "s", "", "parent space (ID or name)")
	cmd.Flags().StringVarP(&f.bucketRef, "bucket", "b", "", "parent bucket (ID or name), or none to clear")
	cmd.Flags().StringVarP(&f.assigneeRef, "assignee", "a", "", "assignee (user ID, email, or full name)")
	cmd.Flags().StringVar(&f.parentRef, "parent", "", "parent goal (ID or name)")
	cmd.Flags().StringVar(&f.description, "description", "", "goal description (Markdown)")
	cmd.Flags().StringVarP(&f.horizon, "horizon", "H", "", "horizon: day|week|month|quarter|year|decade|life, or none to clear")
	cmd.Flags().StringVar(&f.color, "color", "", "palette color (e.g. #ecce32), or none to clear")
	cmd.Flags().StringVarP(&f.date, "date", "d", "", "due date: YYYY-MM-DD, today, friday, +3d, or none to clear")
	cmd.Flags().StringVar(&f.startTime, "start-time", "", "start time of day (HH:MM, e.g. 09:00 or 9am), or none to clear")
	cmd.Flags().StringVar(&f.endTime, "end-time", "", "end time of day (HH:MM, e.g. 17:30 or 5:30pm), or none to clear")
	cmd.Flags().BoolVar(&f.checked, "checked", false, "whether the goal is checked/done")
	addAttachFlag(cmd, &f.attach)
	cmd.Flags().BoolVar(&f.public, "public", false, "whether anyone with the goal's URL can view it")
	cmd.Flags().IntVar(&f.horizonSequenceNo, "horizon-sequence-no", 0, "sort order within the horizon")
	cmd.Flags().IntVar(&f.bucketSequenceNo, "bucket-sequence-no", 0, "sort order within the parent bucket")
	cmd.Flags().IntVar(&f.subgoalSequenceNo, "subgoal-sequence-no", 0, "sort order among the parent goal's subgoals")
	cmd.Flags().IntVar(&f.assigneeSequenceNo, "assignee-sequence-no", 0, "sort order in the Team section and Inbox")
	completeEnum(cmd, "horizon", enumHorizon, true)
	completeEnum(cmd, "color", enumColor, true)
}

func (f *goalFields) build(cmd *cobra.Command, client *api.ClientWithResponses) (map[string]any, error) {
	if err := validateEnum(cmd, "horizon", enumHorizon, true); err != nil {
		return nil, err
	}
	if err := validateEnum(cmd, "color", enumColor, true); err != nil {
		return nil, err
	}
	f.color = normalizeColor(f.color)
	body, err := loadBodyFromFile(cmd, f.file)
	if err != nil {
		return nil, err
	}
	ifChanged(cmd, "name", "name", f.name, body)
	ifChanged(cmd, "description", "description", f.description, body)
	ifChanged(cmd, "checked", "checked", f.checked, body)
	ifChanged(cmd, "public", "public", f.public, body)
	// horizon and color are nullable: "none" clears them.
	nullableString(cmd, "horizon", "horizon", f.horizon, body)
	nullableString(cmd, "color", "color", f.color, body)
	if cmd.Flags().Changed("date") {
		v, err := dateBody("date", f.date)
		if err != nil {
			return nil, err
		}
		body["date"] = v
	}
	for _, tf := range []struct{ flag, key, val string }{
		{"start-time", "start_time", f.startTime},
		{"end-time", "end_time", f.endTime},
	} {
		if !cmd.Flags().Changed(tf.flag) {
			continue
		}
		v, err := clockBody(tf.flag, tf.val)
		if err != nil {
			return nil, err
		}
		body[tf.key] = v
	}
	ifChanged(cmd, "horizon-sequence-no", "horizon_sequence_no", f.horizonSequenceNo, body)
	ifChanged(cmd, "bucket-sequence-no", "bucket_sequence_no", f.bucketSequenceNo, body)
	ifChanged(cmd, "subgoal-sequence-no", "subgoal_sequence_no", f.subgoalSequenceNo, body)
	ifChanged(cmd, "assignee-sequence-no", "assignee_sequence_no", f.assigneeSequenceNo, body)
	if cmd.Flags().Changed("space") {
		id, err := resolveSpaceRef(cmd.Context(), cmd, client, f.spaceRef)
		if err != nil {
			return nil, err
		}
		body["space_id"] = id
	}
	if cmd.Flags().Changed("bucket") {
		if dates.IsNone(f.bucketRef) {
			body["bucket_id"] = nil
		} else {
			id, err := resolveBucketRef(cmd.Context(), cmd, client, f.bucketRef)
			if err != nil {
				return nil, err
			}
			body["bucket_id"] = id
		}
	}
	if cmd.Flags().Changed("assignee") {
		if dates.IsNone(f.assigneeRef) {
			body["assignee_id"] = nil
		} else {
			id, err := resolveUserRef(cmd.Context(), cmd, client, f.assigneeRef)
			if err != nil {
				return nil, err
			}
			body["assignee_id"] = id
		}
	}
	if cmd.Flags().Changed("parent") {
		if dates.IsNone(f.parentRef) {
			body["parent_id"] = nil
		} else {
			id, err := resolveGoalRef(cmd.Context(), cmd, client, f.parentRef)
			if err != nil {
				return nil, err
			}
			body["parent_id"] = id
		}
	}
	return body, nil
}

func newGoalsCreateCmd() *cobra.Command {
	var f goalFields
	cmd := &cobra.Command{
		Use:   "create [name]",
		Short: "Create a goal",
		Args:  optionalPositional("name"),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newAPIClient(cmd.Context())
			if err != nil {
				return err
			}
			body, err := f.build(cmd, client)
			if err != nil {
				return err
			}
			if len(args) == 1 {
				body["name"] = args[0]
			}
			ct, r, err := encodeBody(body, f.attach, "goals", false)
			if err != nil {
				return err
			}
			resp, err := client.GoalsCreateWithBodyWithResponse(cmd.Context(), &api.GoalsCreateParams{Fields: fieldsParam(cmd)}, ct, r)
			if err != nil {
				return err
			}
			if resp.JSON201 == nil {
				return apiError(resp.StatusCode(), resp.Body)
			}
			return renderOrFail(cmd, resp.JSON201, (&goalTabular{[]api.Goal{*resp.JSON201}}).build())
		},
	}
	addGoalFields(cmd, &f)
	return withFields[api.Goal](cmd)
}

func newGoalsUpdateCmd() *cobra.Command {
	var f goalFields
	cmd := &cobra.Command{
		Use:   "update <id>",
		Short: "Partially update a goal (PATCH)",
		Long: "Partially update a goal (PATCH).\n\n" +
			"--space moves the goal to another space. Its bucket, parent, and assignee " +
			"must be valid there: replace them or clear them with none in the same command.",
		Example: "  timestripe goals update <id> --space Work --bucket none --parent none",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newAPIClient(cmd.Context())
			if err != nil {
				return err
			}
			body, err := f.build(cmd, client)
			if err != nil {
				return err
			}
			ct, r, err := encodeBody(body, f.attach, "goals", true)
			if err != nil {
				return err
			}
			resp, err := client.GoalsPartialUpdateWithBodyWithResponse(cmd.Context(), args[0], &api.GoalsPartialUpdateParams{Fields: fieldsParam(cmd)}, ct, r)
			if err != nil {
				return err
			}
			if resp.JSON200 == nil {
				return apiError(resp.StatusCode(), resp.Body)
			}
			return renderOrFail(cmd, resp.JSON200, (&goalTabular{[]api.Goal{*resp.JSON200}}).build())
		},
	}
	addGoalFields(cmd, &f)
	return withFields[api.Goal](cmd)
}

func newGoalsAttachCmd() *cobra.Command {
	return withFilename(&cobra.Command{
		Use:   "attach <id> <file>...",
		Short: "Upload files and append them to the goal's description",
		Long: "Upload one or more files as attachments on a goal. Each is appended, in order, " +
			"to the goal's description as an inline image or link. Use \"-\" " +
			"for <file> to read from stdin, and --filename to name it.",
		Example: "  timestripe goals attach <id> photo.png notes.pdf\n" +
			"  timestripe goals attach <id> - --filename report.pdf < report.pdf",
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newAPIClient(cmd.Context())
			if err != nil {
				return err
			}
			return attachEach(cmd, "goal", args[0], args[1:], func(ct string, r io.Reader) (int, []byte, error) {
				resp, err := client.GoalsAttachmentsCreateWithBodyWithResponse(cmd.Context(), args[0], nil, ct, r)
				if err != nil {
					return 0, nil, err
				}
				return resp.StatusCode(), resp.Body, nil
			})
		},
	})
}

func newGoalsDeleteCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "delete <id>",
		Short: "Delete a goal",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := newAPIClient(cmd.Context())
			if err != nil {
				return err
			}
			resp, err := client.GoalsDestroyWithResponse(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if resp.StatusCode() < 200 || resp.StatusCode() >= 300 {
				return apiError(resp.StatusCode(), resp.Body)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Deleted goal %s\n", args[0])
			return nil
		},
	}
}

type goalTabular struct{ Goals []api.Goal }

func (g *goalTabular) build() *output.Tabular {
	t := &output.Tabular{Headers: []string{"ID", "NAME", "HORIZON", "DATE", "CHECKED", "SPACE"}}
	for _, gl := range g.Goals {
		horizon := ""
		if gl.Horizon != nil {
			horizon = string(*gl.Horizon)
		}
		date := ""
		if gl.Date != nil {
			date = gl.Date.Time.Format("2006-01-02")
		}
		t.Rows = append(t.Rows, []string{
			ptrStr(gl.Id), ptrStr(gl.Name), horizon, date, ptrBool(gl.Checked), gl.SpaceId,
		})
	}
	return t
}
