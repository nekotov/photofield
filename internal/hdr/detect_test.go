package hdr

import (
	"strings"
	"testing"
	"time"

	"photofield/internal/image"
)

func testRow(id int, at time.Time, mode string, seq, length int, ev float64) image.BracketMetaRow {
	return image.BracketMetaRow{
		Id:       image.ImageId(id),
		Path:     "/photos/IMG_" + string(rune('0'+id)) + ".ARW",
		DateTime: at,
		Width:    6000,
		Height:   4000,
		Meta: image.BracketMeta{
			CameraModel:          "SLT-A77V",
			ReleaseMode:          mode,
			SequenceNumber:       seq,
			SequenceLength:       length,
			ExposureCompensation: ev,
			ExposureTime:         0.008,
			FNumber:              4,
			ISO:                  100,
		},
	}
}

func TestDetectGroupsSonyBracket(t *testing.T) {
	base := time.Date(2026, 11, 28, 16, 1, 0, 0, time.UTC)
	rows := []image.BracketMetaRow{
		testRow(1, base.Add(7*time.Second), "Normal", 0, 1, 0),
		testRow(2, base.Add(8*time.Second), "Normal", 0, 1, 0),
		testRow(3, base.Add(10*time.Second), "Normal", 0, 1, 0),
		testRow(4, base.Add(23*time.Second), "Single-frame - Exposure Bracketing", 1, 3, 0),
		testRow(5, base.Add(33*time.Second), "Single-frame - Exposure Bracketing", 1, 3, 0),
		testRow(6, base.Add(35*time.Second), "Single-frame - Exposure Bracketing", 2, 3, -3),
		testRow(7, base.Add(37*time.Second), "Single-frame - Exposure Bracketing", 3, 3, 3),
		testRow(8, base.Add(4*time.Minute+16*time.Second), "Normal", 0, 1, 0),
		testRow(9, base.Add(4*time.Minute+17*time.Second), "Normal", 0, 1, 0),
	}

	groups := DetectGroups(rows, []string{".arw"})
	if len(groups) != 1 {
		t.Fatalf("expected 1 group, got %d: %+v", len(groups), groups)
	}
	group := groups[0]
	if group.Kind != image.BracketKindBracket {
		t.Fatalf("expected bracket group, got %q", group.Kind)
	}
	if len(group.Members) != 3 {
		t.Fatalf("expected 3 members, got %d", len(group.Members))
	}
	if group.Leader.Id != 5 {
		t.Fatalf("expected 0 EV frame 5 as leader, got %d", group.Leader.Id)
	}
	if !group.Complete {
		t.Fatal("expected complete group")
	}
	if group.EVSpan != 6 {
		t.Fatalf("expected 6 EV span, got %v", group.EVSpan)
	}
	if group.Members[0].Id != 5 || group.Members[1].Id != 6 || group.Members[2].Id != 7 {
		t.Fatalf("unexpected member order: %+v", group.Members)
	}
}

func TestDetectGroupsGenericWithZeroEVFrame(t *testing.T) {
	base := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	rows := []image.BracketMetaRow{
		testRow(1, base, "", 0, 0, 0),
		testRow(2, base.Add(1*time.Second), "", 0, 0, -2),
		testRow(3, base.Add(2*time.Second), "", 0, 0, 2),
	}
	// The zero-EV frame has no bracketing tag and no compensation; it should be
	// included because it lies between the two bracketed exposures.
	groups := DetectGroups(rows, []string{".arw"})
	if len(groups) != 1 {
		t.Fatalf("expected 1 group, got %d", len(groups))
	}
	if len(groups[0].Members) != 3 {
		t.Fatalf("expected 3 members, got %d", len(groups[0].Members))
	}
	if groups[0].Leader.Id != 1 {
		t.Fatalf("expected zero EV frame as leader, got %d", groups[0].Leader.Id)
	}
}

func TestDetectGroupsInCameraHDR(t *testing.T) {
	row := testRow(1, time.Now(), "Normal", 0, 1, 0)
	row.Meta.InCameraHDR = true
	groups := DetectGroups([]image.BracketMetaRow{row}, []string{".arw"})
	if len(groups) != 1 {
		t.Fatalf("expected 1 group, got %d", len(groups))
	}
	if groups[0].Kind != image.BracketKindInCameraHDR {
		t.Fatalf("expected in-camera HDR group, got %q", groups[0].Kind)
	}
}

func TestDetectGroupsSkipsLoneBracketFrame(t *testing.T) {
	row := testRow(1, time.Now(), "Single-frame - Exposure Bracketing", 1, 3, 0)
	groups := DetectGroups([]image.BracketMetaRow{row}, []string{".arw"})
	if len(groups) != 0 {
		t.Fatalf("expected no groups, got %d", len(groups))
	}
}

func TestDetectGroupsContinuousModeBracket(t *testing.T) {
	base := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	mode := "Continuous - Speed/Advance Priority"
	rows := []image.BracketMetaRow{
		testRow(1, base, mode, 1, 0, 0),
		testRow(2, base.Add(time.Second), mode, 2, 0, -3),
		testRow(3, base.Add(2*time.Second), mode, 3, 0, 3),
	}

	groups := DetectGroups(rows, []string{".arw"})
	if len(groups) != 1 {
		t.Fatalf("expected 1 group, got %d", len(groups))
	}
	if groups[0].Kind != image.BracketKindBracket {
		t.Fatalf("expected bracket group, got %q", groups[0].Kind)
	}
	if len(groups[0].Members) != 3 {
		t.Fatalf("expected 3 members, got %d", len(groups[0].Members))
	}
}

func TestDetectGroupsContinuousSequenceSameTimestamp(t *testing.T) {
	base := time.Date(2026, 11, 28, 10, 35, 41, 0, time.UTC)
	mode := "Continuous - Speed/Advance Priority"
	// Database ordering can put frames with the same captured second in
	// reverse sequence order. Detection must sort by sequence number.
	rows := []image.BracketMetaRow{
		testRow(7, base, mode, 4, 0, 0),
		testRow(8, base, mode, 3, 0, 0),
		testRow(9, base, mode, 2, 0, 0),
		testRow(10, base, mode, 1, 0, 0),
	}

	groups := DetectGroups(rows, []string{".arw"})
	if len(groups) != 1 {
		t.Fatalf("expected 1 continuous group, got %d: %+v", len(groups), groups)
	}
	group := groups[0]
	if len(group.Members) != 4 {
		t.Fatalf("expected 4 members, got %d", len(group.Members))
	}
	if group.Leader.Id != 10 {
		t.Fatalf("expected frame 10 as leader, got %d", group.Leader.Id)
	}
	wantOrder := []image.ImageId{10, 9, 8, 7}
	for i, want := range wantOrder {
		if group.Members[i].Id != want {
			t.Fatalf("member %d: got %d, want %d", i, group.Members[i].Id, want)
		}
	}
}

func TestDetectGroupsContinuousSequence(t *testing.T) {
	base := time.Date(2026, 11, 28, 10, 35, 41, 0, time.UTC)
	mode := "Continuous - Speed/Advance Priority"
	rows := []image.BracketMetaRow{
		testRow(1, base, mode, 1, 0, 0),
		testRow(2, base.Add(200*time.Millisecond), mode, 2, 0, 0),
		testRow(3, base.Add(400*time.Millisecond), mode, 3, 0, 0),
		testRow(4, base.Add(600*time.Millisecond), mode, 4, 0, 0),
		testRow(5, base.Add(2*time.Second), mode, 1, 0, 0),
		testRow(6, base.Add(2200*time.Millisecond), mode, 2, 0, 0),
		testRow(7, base.Add(2400*time.Millisecond), mode, 3, 0, 0),
	}

	groups := DetectGroups(rows, []string{".arw"})
	if len(groups) != 2 {
		t.Fatalf("expected 2 continuous groups, got %d: %+v", len(groups), groups)
	}
	for i, wantMembers := range []int{4, 3} {
		group := groups[i]
		if group.Kind != image.BracketKindContinuous {
			t.Fatalf("group %d: expected continuous kind, got %q", i, group.Kind)
		}
		if len(group.Members) != wantMembers {
			t.Fatalf("group %d: expected %d members, got %d", i, wantMembers, len(group.Members))
		}
		if group.Leader.Id != group.Members[0].Id {
			t.Fatalf("group %d: expected first sequence frame as leader", i)
		}
		if !strings.HasPrefix(group.ID, "ct-") {
			t.Fatalf("group %d: expected ct- group id, got %q", i, group.ID)
		}
	}
	if groups[0].Leader.Id != 1 || groups[1].Leader.Id != 5 {
		t.Fatalf("unexpected continuous leaders: %d, %d", groups[0].Leader.Id, groups[1].Leader.Id)
	}
}

func TestDetectGroupsSkipsDifferentSizeHDRFrame(t *testing.T) {
	base := time.Date(2026, 11, 28, 16, 1, 0, 0, time.UTC)
	zero := testRow(2, base.Add(1*time.Second), "", 0, 0, 0)
	zero.Width = 2000
	zero.Height = 3000
	rows := []image.BracketMetaRow{
		testRow(1, base, "Single-frame - Exposure Bracketing", 1, 3, -3),
		zero,
		testRow(3, base.Add(2*time.Second), "Single-frame - Exposure Bracketing", 3, 3, 3),
	}

	groups := DetectGroups(rows, []string{".arw"})
	if len(groups) != 1 {
		t.Fatalf("expected 1 group, got %d", len(groups))
	}
	if len(groups[0].Members) != 2 {
		t.Fatalf("expected 2 members, got %d: %+v", len(groups[0].Members), groups[0].Members)
	}
}

func TestDetectGroupsSkipsHDROutputPath(t *testing.T) {
	base := time.Date(2026, 11, 28, 16, 1, 0, 0, time.UTC)
	output := testRow(2, base.Add(1*time.Second), "", 0, 0, 0)
	output.Path = "/photos/DSC00755-HDR-16bit.dng"
	rows := []image.BracketMetaRow{
		testRow(1, base, "Single-frame - Exposure Bracketing", 1, 3, -3),
		output,
		testRow(3, base.Add(2*time.Second), "Single-frame - Exposure Bracketing", 3, 3, 3),
	}

	groups := DetectGroups(rows, []string{".arw"})
	if len(groups) != 1 {
		t.Fatalf("expected 1 group, got %d", len(groups))
	}
	if len(groups[0].Members) != 2 {
		t.Fatalf("expected 2 members, got %d: %+v", len(groups[0].Members), groups[0].Members)
	}
}
