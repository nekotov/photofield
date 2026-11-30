package image

import (
	"math"
	"time"
)

const (
	BracketKindBracket     = "bracket"
	BracketKindInCameraHDR = "in-camera-hdr"
	BracketKindContinuous  = "continuous"
)

// BracketMeta is the exposure/bracketing metadata used to detect HDR bracket
// sets and continuous sequences. It is kept separately from Info in the cache
// database.
type BracketMeta struct {
	CameraModel          string
	ReleaseMode          string
	SequenceNumber       int
	SequenceLength       int
	ShotNumber           int
	ExposureCompensation float64
	ExposureTime         float64 // seconds
	FNumber              float64
	ISO                  float64
	InCameraHDR          bool
}

func (m BracketMeta) IsZero() bool {
	return m.CameraModel == "" &&
		m.ReleaseMode == "" &&
		m.SequenceNumber == 0 &&
		m.SequenceLength == 0 &&
		m.ShotNumber == 0 &&
		m.ExposureCompensation == 0 &&
		m.ExposureTime == 0 &&
		m.FNumber == 0 &&
		m.ISO == 0 &&
		!m.InCameraHDR
}

// CalculatedEV returns an exposure value derived from the actual capture
// settings, if available.
func (m BracketMeta) CalculatedEV() (float64, bool) {
	if m.ExposureTime <= 0 || m.FNumber <= 0 || m.ISO <= 0 {
		return 0, false
	}
	return math.Log2(m.FNumber*m.FNumber/m.ExposureTime) - math.Log2(m.ISO/100), true
}

// BracketMetaRow is a bracket metadata row joined with its file information.
type BracketMetaRow struct {
	Id          ImageId
	Path        string
	DateTime    time.Time
	Width       int
	Height      int
	Orientation Orientation
	Meta        BracketMeta
}

// BracketGroup is the group assignment for one file.
type BracketGroup struct {
	GroupId     string
	LeaderId    ImageId
	MemberIndex int
	MemberCount int
	EV          float64
	EVSpan      float64
	Complete    bool
	Kind        string
}

// BracketMember is one file belonging to a bracket group.
type BracketMember struct {
	Id          ImageId
	Path        string
	MemberIndex int
	EV          float64
}

// BracketGroupRecord is one persisted member row of a bracket group.
type BracketGroupRecord struct {
	FileId      ImageId
	GroupId     string
	LeaderId    ImageId
	MemberIndex int
	MemberCount int
	EV          float64
	Complete    bool
	Kind        string
}
