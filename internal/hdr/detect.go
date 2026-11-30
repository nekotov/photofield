package hdr

import (
	"crypto/sha1"
	"encoding/hex"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"photofield/internal/image"
)

const (
	bracketMaxGap = 6 * time.Second
	bracketMinEV  = 1.0
)

// Group is a detected HDR bracket, in-camera HDR, or continuous sequence.
type Group struct {
	ID       string
	Kind     string
	Complete bool
	Leader   image.BracketMetaRow
	Members  []image.BracketMetaRow
	EVSpan   float64
}

// DetectGroups groups bracket metadata rows into HDR and continuous sets.
func DetectGroups(rows []image.BracketMetaRow, imageExtensions []string) []Group {
	rows = filterRows(rows, imageExtensions)
	if len(rows) == 0 {
		return nil
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].DateTime.Equal(rows[j].DateTime) {
			a := rows[i].Meta.SequenceNumber
			b := rows[j].Meta.SequenceNumber
			if a > 0 && b > 0 && a != b {
				return a < b
			}
			return rows[i].Id < rows[j].Id
		}
		return rows[i].DateTime.Before(rows[j].DateTime)
	})

	bursts := splitBursts(rows)
	groups := make([]Group, 0, len(bursts))
	for _, burst := range bursts {
		// Check for an exposure bracket first. Some cameras report a
		// continuous drive mode for bracketed frames too; exposure metadata
		// must win over the release-mode label.
		if group, ok := groupBurst(burst); ok {
			groups = append(groups, group)
			continue
		}
		if group, ok := groupContinuous(burst); ok {
			groups = append(groups, group)
		}
	}
	return groups
}

// Records converts detected groups into persisted group member rows.
func Records(groups []Group) []image.BracketGroupRecord {
	records := make([]image.BracketGroupRecord, 0)
	for _, group := range groups {
		for i, member := range group.Members {
			records = append(records, image.BracketGroupRecord{
				FileId:      member.Id,
				GroupId:     group.ID,
				LeaderId:    group.Leader.Id,
				MemberIndex: i,
				MemberCount: len(group.Members),
				EV:          evRelativeTo(member, group),
				Complete:    group.Complete,
				Kind:        group.Kind,
			})
		}
	}
	return records
}

func filterRows(rows []image.BracketMetaRow, extensions []string) []image.BracketMetaRow {
	allowed := make(map[string]struct{}, len(extensions))
	for _, ext := range extensions {
		allowed[strings.ToLower(ext)] = struct{}{}
	}
	out := rows[:0]
	for _, row := range rows {
		if isHDROutputPath(row.Path) {
			continue
		}
		if len(extensions) > 0 {
			if _, ok := allowed[strings.ToLower(filepath.Ext(row.Path))]; !ok {
				continue
			}
		}
		out = append(out, row)
	}
	return out
}

// isHDROutputPath reports whether a file is one of the exports produced by
// Photofield's own HDR merge. These files are already combined and must not be
// folded back into bracket groups when copied into a processed album.
func isHDROutputPath(path string) bool {
	name := strings.ToLower(filepath.Base(path))
	return strings.Contains(name, "-hdr.") || strings.Contains(name, "-hdr-16bit.")
}

func splitBursts(rows []image.BracketMetaRow) [][]image.BracketMetaRow {
	bursts := make([][]image.BracketMetaRow, 0)
	var current []image.BracketMetaRow
	for _, row := range rows {
		if len(current) > 0 {
			last := current[len(current)-1]
			gap := row.DateTime.Sub(last.DateTime)
			sameCamera := last.Meta.CameraModel == "" || row.Meta.CameraModel == "" ||
				strings.EqualFold(last.Meta.CameraModel, row.Meta.CameraModel)
			sequenceReset := row.Meta.SequenceNumber == 1 &&
				last.Meta.SequenceNumber > 0 &&
				(row.Meta.SequenceLength > 1 ||
					isContinuousMode(row.Meta.ReleaseMode) ||
					isContinuousMode(last.Meta.ReleaseMode))
			if gap > bracketMaxGap || !sameCamera || sequenceReset {
				bursts = append(bursts, current)
				current = nil
			}
		}
		current = append(current, row)
	}
	if len(current) > 0 {
		bursts = append(bursts, current)
	}
	return bursts
}

func groupContinuous(burst []image.BracketMetaRow) (Group, bool) {
	members := make([]image.BracketMetaRow, 0, len(burst))
	for _, row := range burst {
		if isContinuousMode(row.Meta.ReleaseMode) {
			members = append(members, row)
		}
	}
	if len(members) < 2 {
		return Group{}, false
	}
	sort.SliceStable(members, func(i, j int) bool {
		a := members[i].Meta.SequenceNumber
		b := members[j].Meta.SequenceNumber
		if a > 0 && b > 0 && a != b {
			return a < b
		}
		if members[i].DateTime.Equal(members[j].DateTime) {
			return members[i].Id < members[j].Id
		}
		return members[i].DateTime.Before(members[j].DateTime)
	})

	// The first frame of the sequence is the natural cover image.
	leader := members[0]
	return Group{
		ID:       groupIDWithPrefix("ct-", members),
		Kind:     image.BracketKindContinuous,
		Complete: true,
		Leader:   leader,
		Members:  members,
	}, true
}

func groupBurst(burst []image.BracketMetaRow) (Group, bool) {
	candidates := make([]image.BracketMetaRow, 0, len(burst))
	for _, row := range burst {
		if isCandidate(row) {
			candidates = append(candidates, row)
		}
	}
	if len(candidates) == 0 {
		return Group{}, false
	}

	// A single in-camera HDR file is already merged by the camera.
	if len(candidates) == 1 {
		row := candidates[0]
		if row.Meta.InCameraHDR && !isBracketMode(row.Meta.ReleaseMode) &&
			row.Meta.SequenceLength <= 1 {
			return Group{
				ID:       groupID([]image.BracketMetaRow{row}),
				Kind:     image.BracketKindInCameraHDR,
				Complete: true,
				Leader:   row,
				Members:  []image.BracketMetaRow{row},
			}, true
		}
		return Group{}, false
	}

	useCompensation := false
	for _, row := range candidates {
		if math.Abs(row.Meta.ExposureCompensation) >= 0.01 {
			useCompensation = true
			break
		}
	}
	evs := make([]float64, len(candidates))
	for i, row := range candidates {
		evs[i] = evForRow(row, useCompensation)
	}
	minEV, maxEV := minMax(evs)
	span := maxEV - minEV
	if span < bracketMinEV {
		return Group{}, false
	}

	// Include the zero-EV (or otherwise non-candidate) frame between the
	// bracketed exposures when it belongs to the same burst.
	members := make([]image.BracketMetaRow, 0, len(burst))
	seen := make(map[image.ImageId]struct{}, len(burst))
	for _, row := range candidates {
		members = append(members, row)
		seen[row.Id] = struct{}{}
	}
	for _, row := range burst {
		if _, ok := seen[row.Id]; ok {
			continue
		}
		ev := evForRow(row, useCompensation)
		if ev < minEV-0.5 || ev > maxEV+0.5 {
			continue
		}
		if !matchesCandidateDimensions(row, candidates) {
			continue
		}
		members = append(members, row)
	}
	sort.SliceStable(members, func(i, j int) bool {
		if members[i].DateTime.Equal(members[j].DateTime) {
			return members[i].Id < members[j].Id
		}
		return members[i].DateTime.Before(members[j].DateTime)
	})

	leader := chooseLeader(members, useCompensation)
	expected := 0
	complete := true
	for _, row := range members {
		if row.Meta.SequenceLength > expected {
			expected = row.Meta.SequenceLength
		}
	}
	if expected > 0 && len(members) < expected {
		complete = false
	}

	return Group{
		ID:       groupID(members),
		Kind:     image.BracketKindBracket,
		Complete: complete,
		Leader:   leader,
		Members:  members,
		EVSpan:   span,
	}, true
}

// matchesCandidateDimensions rejects unrelated files, such as a processed
// HDR export, that happen to share a timestamp with a bracket set. Unknown
// dimensions are allowed through for backwards compatibility.
func matchesCandidateDimensions(row image.BracketMetaRow, candidates []image.BracketMetaRow) bool {
	if row.Width <= 0 || row.Height <= 0 {
		return true
	}
	for _, candidate := range candidates {
		if candidate.Width <= 0 || candidate.Height <= 0 {
			return true
		}
		if row.Width == candidate.Width && row.Height == candidate.Height {
			return true
		}
	}
	return false
}

func isCandidate(row image.BracketMetaRow) bool {
	if row.Meta.InCameraHDR {
		return true
	}
	if isBracketMode(row.Meta.ReleaseMode) {
		return true
	}
	if row.Meta.SequenceLength > 1 {
		return true
	}
	return math.Abs(row.Meta.ExposureCompensation) >= 0.5
}

func isBracketMode(mode string) bool {
	return strings.Contains(strings.ToLower(mode), "bracket")
}

func isContinuousMode(mode string) bool {
	return strings.Contains(strings.ToLower(mode), "continuous")
}

func evForRow(row image.BracketMetaRow, useCompensation bool) float64 {
	if useCompensation {
		return row.Meta.ExposureCompensation
	}
	if ev, ok := row.Meta.CalculatedEV(); ok {
		return ev
	}
	return row.Meta.ExposureCompensation
}

func chooseLeader(members []image.BracketMetaRow, useCompensation bool) image.BracketMetaRow {
	leaderIndex := 0
	if useCompensation {
		best := math.MaxFloat64
		for i, row := range members {
			if abs := math.Abs(row.Meta.ExposureCompensation); abs < best {
				best = abs
				leaderIndex = i
			}
		}
		return members[leaderIndex]
	}

	evs := make([]float64, len(members))
	for i, row := range members {
		evs[i] = evForRow(row, false)
	}
	sorted := append([]float64(nil), evs...)
	sort.Float64s(sorted)
	median := sorted[len(sorted)/2]
	best := math.MaxFloat64
	for i, ev := range evs {
		if d := math.Abs(ev - median); d < best {
			best = d
			leaderIndex = i
		}
	}
	return members[leaderIndex]
}

func minMax(values []float64) (float64, float64) {
	min, max := values[0], values[0]
	for _, v := range values[1:] {
		if v < min {
			min = v
		}
		if v > max {
			max = v
		}
	}
	return min, max
}

func evRelativeTo(row image.BracketMetaRow, group Group) float64 {
	useCompensation := false
	for _, member := range group.Members {
		if math.Abs(member.Meta.ExposureCompensation) >= 0.01 {
			useCompensation = true
			break
		}
	}
	return evForRow(row, useCompensation) - evForRow(group.Leader, useCompensation)
}

func groupID(members []image.BracketMetaRow) string {
	return groupIDWithPrefix("br-", members)
}

func groupIDWithPrefix(prefix string, members []image.BracketMetaRow) string {
	paths := make([]string, len(members))
	for i, member := range members {
		paths[i] = member.Path
	}
	sort.Strings(paths)
	sum := sha1.Sum([]byte(strings.Join(paths, "\n")))
	return prefix + hex.EncodeToString(sum[:8])
}
