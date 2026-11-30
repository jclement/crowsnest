package layout

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestWorkLabel(t *testing.T) {
	for _, tc := range []struct{ name, project, title, want string }{
		{"project and work", "Tokengesture", "Fix the menu bar", "Tokengesture: Fix the menu bar"},
		{"an unfiled job is its title", "", "Tidy the downloads folder", "Tidy the downloads folder"},
		{"a long title ends at a word", "Tallyho", "Build Tally Ho, an iPhone card-game scorekeeper", "Tallyho: Build Tally Ho, an iPhone card-game…"},
		{"punctuation before the cut goes", "", "Make the settings page work on phones, tablets and desktops", "Make the settings page work on phones…"},
		{"one long word is cut inside it", "", strings.Repeat("x", 60), strings.Repeat("x", 39) + "…"},
		{"exactly the limit is whole", "", strings.Repeat("y", 40), strings.Repeat("y", 40)},
		{"characters, not bytes", "", strings.Repeat("é", 40), strings.Repeat("é", 40)},
		{"the project is not said twice", "Tallyho", "tallyho: new scorecard", "tallyho: new scorecard"},
		{"another name's prefix is not the project", "Tally", "Tallyho scorecard", "Tally: Tallyho scorecard"},
		{"the project's name as a whole word is", "Tally", "Tally scorecard", "Tally scorecard"},
		{"control and format characters go", "A\tB", "Fix\x1b[31m the\n\u202ebug\u200b now", "A B: Fix [31m the bug now"},
		{"slashes, colons and emoji stay", "web", "api/v1: 🎉 launch", "web: api/v1: 🎉 launch"},
		{"nothing to show", "web", " \n\x00", "web: job j_7"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := WorkLabel(tc.project, tc.title, "j_7")
			if got != tc.want || !utf8.ValidString(got) {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWorkLabelsTellEqualNamesApart(t *testing.T) {
	got := WorkLabels([]Work{
		{JobID: 3, Project: "web", Title: "Fix the bug"},
		{JobID: 4, Project: "web", Title: "fix the  bug"},
		{JobID: 5, Project: "api", Title: "Fix the bug"},
		{JobID: 6, Title: "Fix the bug"},
	})
	want := map[int64]string{3: "web: Fix the bug (j_3)", 4: "web: fix the bug (j_4)", 5: "api: Fix the bug", 6: "Fix the bug"}
	for id, label := range want {
		if got[id] != label {
			t.Errorf("j_%d is %q, want %q", id, got[id], label)
		}
	}
}

func TestProjectAndTabLabels(t *testing.T) {
	for _, tc := range []struct{ got, want string }{
		{ProjectLabel("Tally  Ho\n", "tally-ho"), "Tally Ho"},
		{ProjectLabel("\x00", "tally-ho"), "tally-ho"},
		{TabLabel("builder", 3), "builder j_3"},
		{TabLabel("", 12), "job j_12"},
	} {
		if tc.got != tc.want {
			t.Errorf("got %q, want %q", tc.got, tc.want)
		}
	}
}

func TestMoves(t *testing.T) {
	orch := Space{ID: "orch", Kind: KindOrchestrator}
	home := func(id string, project int64) Space { return Space{ID: id, Kind: KindProject, ProjectID: project} }
	job := func(id string, project, n int64) Space {
		return Space{ID: id, Kind: KindJob, ProjectID: project, JobID: n}
	}
	placed := func(s Space) Space { s.Placed = true; return s }
	for _, tc := range []struct {
		name   string
		order  string
		spaces []Space
		want   string
	}{
		{
			"the old session: scattered, with a foreign workspace in it",
			"orch A foreign j3 T C j7 G",
			[]Space{orch, home("A", 1), job("j3", 2, 3), home("T", 2), home("C", 3), home("G", 4), job("j7", 4, 7)},
			"orch A foreign T j3 C G j7",
		},
		{"the orchestrator goes first", "mine A orch", []Space{orch, home("A", 1)}, "orch mine A"},
		{"siblings by job id", "A j9 j2 j5", []Space{home("A", 1), job("j9", 1, 9), job("j2", 1, 2), job("j5", 1, 5)}, "A j2 j5 j9"},
		{"unfiled jobs follow the orchestrator", "orch A x u4 u2", []Space{orch, home("A", 1), job("u4", 0, 4), job("u2", 0, 2)}, "orch u2 u4 A x"},
		{"unfiled jobs with no orchestrator lead", "A u2 u4", []Space{home("A", 1), job("u2", 0, 2), job("u4", 0, 4)}, "u2 u4 A"},
		{"a new job goes after its placed siblings", "A j1 B new", []Space{placed(home("A", 1)), placed(job("j1", 1, 1)), placed(home("B", 2)), job("new", 1, 8)}, "A j1 new B"},
		{"a new project workspace goes before its jobs", "j1 j2 B new", []Space{placed(job("j1", 1, 1)), placed(job("j2", 1, 2)), placed(home("B", 2)), home("new", 1)}, "new j1 j2 B"},
		{"a job without a project workspace joins its sibling", "j1 B new", []Space{placed(job("j1", 1, 1)), placed(home("B", 2)), job("new", 1, 2)}, "j1 new B"},
		{"a first job without one stays", "B x new", []Space{placed(home("B", 2)), job("new", 1, 2)}, "B x new"},
		{"what the human moved stays", "j1 foreign B A orch", []Space{placed(orch), placed(home("A", 1)), placed(home("B", 2)), placed(job("j1", 1, 1))}, "j1 foreign B A orch"},
		{"a closed workspace is ignored", "A", []Space{orch, home("A", 1), job("gone", 1, 1)}, "A"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			order := strings.Fields(tc.order)
			moves := Moves(order, tc.spaces)
			got := apply(order, moves)
			if strings.Join(got, " ") != tc.want {
				t.Fatalf("got %v by %v, want %s", got, moves, tc.want)
			}
			ours := map[string]bool{}
			for _, space := range tc.spaces {
				ours[space.ID] = !space.Placed
			}
			for _, move := range moves {
				if !ours[move.ID] {
					t.Errorf("moved %s, which is not waiting to be placed", move.ID)
				}
			}
			if again := Moves(got, tc.spaces); len(again) != 0 && !slices.Equal(apply(got, again), got) {
				t.Errorf("a second run gives %v", apply(got, again))
			}
		})
	}
}

func apply(order []string, moves []Move) []string {
	for _, move := range moves {
		order = moveBefore(order, move.ID, move.Before)
	}
	return order
}
