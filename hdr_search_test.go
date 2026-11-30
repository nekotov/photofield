package main

import (
	"path/filepath"
	"slices"
	"testing"

	"photofield/internal/image"
	"photofield/internal/search"
)

func collectHDRListedPaths(t *testing.T, db *image.Database, query string, stackHDR bool) []string {
	t.Helper()
	return collectHDRListedPathsWithOptions(t, db, query, stackHDR, "", false)
}

func collectHDRListedPathsWithOptions(t *testing.T, db *image.Database, query string, stackHDR bool, expandGroup string, unstackBursts bool) []string {
	t.Helper()

	parsed, err := search.Parse(query)
	if err != nil {
		t.Fatalf("parse %q: %v", query, err)
	}
	expr, err := parsed.Expression()
	if err != nil {
		t.Fatalf("expression %q: %v", query, err)
	}

	var paths []string
	results, _ := db.List([]string{"/photos"}, image.ListOptions{
		Expression:     expr,
		StackHDR:       stackHDR,
		ExpandHDRGroup: expandGroup,
		UnstackBursts:  unstackBursts,
	})
	for result := range results {
		path, ok := db.GetPathFromId(result.Id)
		if !ok {
			t.Fatalf("missing path for image id %d", result.Id)
		}
		paths = append(paths, path)
	}
	slices.Sort(paths)
	return paths
}

func TestListHDRQualifier(t *testing.T) {
	db := image.NewDatabase(filepath.Join(t.TempDir(), "photofield.db"), migrations)
	defer db.Close()

	paths := []string{
		"/photos/hdr-leader.jpg",
		"/photos/hdr-member.jpg",
		"/photos/in-camera.jpg",
		"/photos/continuous-leader.jpg",
		"/photos/continuous-member.jpg",
		"/photos/normal.jpg",
	}
	for _, path := range paths {
		if err := db.Write(path, image.Info{}, image.AppendPath); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	<-db.CommitBarrier()

	ids := make(map[string]image.ImageId, len(paths))
	infos, _ := db.List([]string{"/photos"}, image.ListOptions{})
	for info := range infos {
		path, ok := db.GetPathFromId(info.Id)
		if !ok {
			t.Fatalf("missing path for image id %d", info.Id)
		}
		ids[path] = info.Id
	}

	leaderId := ids["/photos/hdr-leader.jpg"]
	inCameraId := ids["/photos/in-camera.jpg"]
	continuousId := ids["/photos/continuous-leader.jpg"]
	if err := db.ReplaceBracketGroups([]image.BracketGroupRecord{
		{FileId: leaderId, GroupId: "bracket-1", LeaderId: leaderId, MemberIndex: 0, MemberCount: 2, Complete: true, Kind: image.BracketKindBracket},
		{FileId: ids["/photos/hdr-member.jpg"], GroupId: "bracket-1", LeaderId: leaderId, MemberIndex: 1, MemberCount: 2, EV: 2, Complete: true, Kind: image.BracketKindBracket},
		{FileId: inCameraId, GroupId: "in-camera-1", LeaderId: inCameraId, MemberIndex: 0, MemberCount: 1, Complete: true, Kind: image.BracketKindInCameraHDR},
		{FileId: continuousId, GroupId: "continuous-1", LeaderId: continuousId, MemberIndex: 0, MemberCount: 2, Complete: true, Kind: image.BracketKindContinuous},
		{FileId: ids["/photos/continuous-member.jpg"], GroupId: "continuous-1", LeaderId: continuousId, MemberIndex: 1, MemberCount: 2, Complete: true, Kind: image.BracketKindContinuous},
	}); err != nil {
		t.Fatalf("replace bracket groups: %v", err)
	}

	group, ok := db.GetBracketGroup(leaderId)
	if !ok {
		t.Fatal("missing bracket group for leader")
	}
	if group.EVSpan != 2 {
		t.Fatalf("group EV span = %v, want 2", group.EVSpan)
	}

	testCases := []struct {
		name          string
		query         string
		stackHDR      bool
		expandGroup   string
		unstackBursts bool
		expect        []string
	}{
		{
			name:     "stacks true filter to leaders and in-camera HDR",
			query:    "hdr:true",
			stackHDR: true,
			expect:   []string{"/photos/hdr-leader.jpg", "/photos/in-camera.jpg"},
		},
		{
			name:     "stacks false keeps every bracket frame",
			query:    "hdr:true",
			stackHDR: false,
			expect:   []string{"/photos/hdr-leader.jpg", "/photos/hdr-member.jpg", "/photos/in-camera.jpg"},
		},
		{
			name:     "false excludes HDR but keeps continuous cover",
			query:    "hdr:false",
			stackHDR: true,
			expect:   []string{"/photos/continuous-leader.jpg", "/photos/normal.jpg"},
		},
		{
			name:     "negation excludes HDR but keeps continuous frames",
			query:    "NOT hdr:true",
			stackHDR: false,
			expect:   []string{"/photos/continuous-leader.jpg", "/photos/continuous-member.jpg", "/photos/normal.jpg"},
		},
		{
			name:     "continuous group expands album instead of stacking",
			query:    "group:continuous-1",
			stackHDR: true,
			expect:   []string{"/photos/continuous-leader.jpg", "/photos/continuous-member.jpg"},
		},
		{
			name:     "bracket group expands even when stacking is enabled",
			query:    "group:bracket-1",
			stackHDR: true,
			expect:   []string{"/photos/hdr-leader.jpg", "/photos/hdr-member.jpg"},
		},
		{
			name:        "continuous expand shows frames inline",
			stackHDR:    true,
			expandGroup: "continuous-1",
			expect:      []string{"/photos/continuous-leader.jpg", "/photos/continuous-member.jpg", "/photos/hdr-leader.jpg", "/photos/in-camera.jpg", "/photos/normal.jpg"},
		},
		{
			name:        "bracket expand shows frames inline",
			stackHDR:    true,
			expandGroup: "bracket-1",
			expect:      []string{"/photos/continuous-leader.jpg", "/photos/hdr-leader.jpg", "/photos/hdr-member.jpg", "/photos/in-camera.jpg", "/photos/normal.jpg"},
		},
		{
			name:          "unstacked bursts keep frames separate while HDR stays stacked",
			stackHDR:      true,
			unstackBursts: true,
			expect:        []string{"/photos/continuous-leader.jpg", "/photos/continuous-member.jpg", "/photos/hdr-leader.jpg", "/photos/in-camera.jpg", "/photos/normal.jpg"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			paths := collectHDRListedPathsWithOptions(t, db, tc.query, tc.stackHDR, tc.expandGroup, tc.unstackBursts)
			if !slices.Equal(paths, tc.expect) {
				t.Fatalf("query %q paths = %v, want %v", tc.query, paths, tc.expect)
			}
		})
	}
}

func TestListGroupQualifierMultipleDirs(t *testing.T) {
	db := image.NewDatabase(filepath.Join(t.TempDir(), "photofield.db"), migrations)
	defer db.Close()

	paths := []string{"/photos/leader.jpg", "/other/member.jpg"}
	for _, path := range paths {
		if err := db.Write(path, image.Info{}, image.AppendPath); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	<-db.CommitBarrier()

	ids := make(map[string]image.ImageId, len(paths))
	infos, _ := db.List([]string{"/photos", "/other"}, image.ListOptions{})
	for info := range infos {
		path, ok := db.GetPathFromId(info.Id)
		if !ok {
			t.Fatalf("missing path for image id %d", info.Id)
		}
		ids[path] = info.Id
	}

	leaderId := ids["/photos/leader.jpg"]
	if err := db.ReplaceBracketGroups([]image.BracketGroupRecord{
		{FileId: leaderId, GroupId: "continuous-multi", LeaderId: leaderId, MemberIndex: 0, MemberCount: 2, Complete: true, Kind: image.BracketKindContinuous},
		{FileId: ids["/other/member.jpg"], GroupId: "continuous-multi", LeaderId: leaderId, MemberIndex: 1, MemberCount: 2, Complete: true, Kind: image.BracketKindContinuous},
	}); err != nil {
		t.Fatalf("replace bracket groups: %v", err)
	}

	parsed, err := search.Parse("group:continuous-multi")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	expr, err := parsed.Expression()
	if err != nil {
		t.Fatalf("expression: %v", err)
	}

	var listed []string
	results, _ := db.List([]string{"/photos", "/other"}, image.ListOptions{
		Expression: expr,
		StackHDR:   true,
	})
	for result := range results {
		path, ok := db.GetPathFromId(result.Id)
		if !ok {
			t.Fatalf("missing path for image id %d", result.Id)
		}
		listed = append(listed, path)
	}
	slices.Sort(listed)
	slices.Sort(paths)
	if !slices.Equal(listed, paths) {
		t.Fatalf("group paths = %v, want %v", listed, paths)
	}

	var expanded []string
	results, _ = db.List([]string{"/photos", "/other"}, image.ListOptions{
		StackHDR:       true,
		ExpandHDRGroup: "continuous-multi",
	})
	for result := range results {
		path, ok := db.GetPathFromId(result.Id)
		if !ok {
			t.Fatalf("missing path for image id %d", result.Id)
		}
		expanded = append(expanded, path)
	}
	slices.Sort(expanded)
	if !slices.Equal(expanded, paths) {
		t.Fatalf("expanded paths = %v, want %v", expanded, paths)
	}
}
