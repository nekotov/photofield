package image

import (
	"context"
	"fmt"
	"log"
	"time"

	"zombiezen.com/go/sqlite/sqlitex"
)

// WriteBracketMeta stores the per-file metadata used for bracket detection.
func (source *Database) WriteBracketMeta(id ImageId, bracket BracketMeta) error {
	source.pending <- &InfoWrite{
		Id:   int64(id),
		Type: UpdateBracketMeta,
		Info: Info{Bracket: bracket},
	}
	return nil
}

// ListBracketMeta returns all files that have bracket metadata, joined with
// their path and capture time.
func (source *Database) ListBracketMeta() <-chan BracketMetaRow {
	out := make(chan BracketMetaRow, 1000)
	go func() {
		defer close(out)

		conn := source.pool.Get(context.TODO())
		defer source.pool.Put(conn)

		stmt := conn.Prep(`
			SELECT
				infos.id,
				prefix.str || infos.filename,
				infos.created_at_unix,
				COALESCE(infos.created_at_tz_offset, 0),
				COALESCE(infos.width, 0),
				COALESCE(infos.height, 0),
				COALESCE(infos.orientation, 0),
				COALESCE(bracket_meta.camera_model, ''),
				COALESCE(bracket_meta.release_mode, ''),
				COALESCE(bracket_meta.sequence_number, 0),
				COALESCE(bracket_meta.sequence_length, 0),
				COALESCE(bracket_meta.shot_number, 0),
				COALESCE(bracket_meta.exposure_compensation, 0),
				COALESCE(bracket_meta.exposure_time, 0),
				COALESCE(bracket_meta.f_number, 0),
				COALESCE(bracket_meta.iso, 0),
				COALESCE(bracket_meta.in_camera_hdr, 0)
			FROM bracket_meta
			JOIN infos ON infos.id = bracket_meta.file_id
			JOIN prefix ON prefix.id = infos.path_prefix_id
			WHERE infos.created_at_unix IS NOT NULL
			ORDER BY infos.created_at_unix ASC, infos.id ASC;`)
		defer stmt.Reset()

		for {
			exists, err := stmt.Step()
			if err != nil {
				log.Printf("unable to list bracket metadata: %v", err)
				return
			}
			if !exists {
				return
			}

			unix := stmt.ColumnInt64(2)
			offset := stmt.ColumnInt(3)
			out <- BracketMetaRow{
				Id:          ImageId(stmt.ColumnInt64(0)),
				Path:        stmt.ColumnText(1),
				DateTime:    time.Unix(unix, 0).In(time.FixedZone("", offset*60)),
				Width:       stmt.ColumnInt(4),
				Height:      stmt.ColumnInt(5),
				Orientation: Orientation(stmt.ColumnInt(6)),
				Meta: BracketMeta{
					CameraModel:          stmt.ColumnText(7),
					ReleaseMode:          stmt.ColumnText(8),
					SequenceNumber:       stmt.ColumnInt(9),
					SequenceLength:       stmt.ColumnInt(10),
					ShotNumber:           stmt.ColumnInt(11),
					ExposureCompensation: stmt.ColumnFloat(12),
					ExposureTime:         stmt.ColumnFloat(13),
					FNumber:              stmt.ColumnFloat(14),
					ISO:                  stmt.ColumnFloat(15),
					InCameraHDR:          stmt.ColumnInt(16) != 0,
				},
			}
		}
	}()
	return out
}

// ReplaceBracketGroups atomically replaces all bracket group assignments.
func (source *Database) ReplaceBracketGroups(records []BracketGroupRecord) error {
	conn := source.pool.Get(context.TODO())
	defer source.pool.Put(conn)

	// Detection can race with the metadata writer; wait rather than failing.
	if err := sqlitex.Execute(conn, "PRAGMA busy_timeout = 5000;", nil); err != nil {
		return fmt.Errorf("set bracket groups busy timeout: %w", err)
	}
	if err := sqlitex.Execute(conn, "BEGIN IMMEDIATE;", nil); err != nil {
		return fmt.Errorf("begin bracket groups transaction: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = sqlitex.Execute(conn, "ROLLBACK;", nil)
		}
	}()

	if err := sqlitex.Execute(conn, "DELETE FROM bracket_groups;", nil); err != nil {
		return fmt.Errorf("clear bracket groups: %w", err)
	}

	insert := conn.Prep(`
		INSERT OR REPLACE INTO bracket_groups(
			file_id, group_id, leader_id, member_index, member_count,
			ev, complete, kind, updated_at_unix
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);`)
	defer insert.Reset()

	now := time.Now().Unix()
	for _, r := range records {
		complete := 0
		if r.Complete {
			complete = 1
		}
		insert.BindInt64(1, int64(r.FileId))
		insert.BindText(2, r.GroupId)
		insert.BindInt64(3, int64(r.LeaderId))
		insert.BindInt64(4, int64(r.MemberIndex))
		insert.BindInt64(5, int64(r.MemberCount))
		insert.BindFloat(6, r.EV)
		insert.BindInt64(7, int64(complete))
		insert.BindText(8, r.Kind)
		insert.BindInt64(9, now)
		if _, err := insert.Step(); err != nil {
			return fmt.Errorf("insert bracket group member %d: %w", r.FileId, err)
		}
		if err := insert.Reset(); err != nil {
			return err
		}
	}

	if err := sqlitex.Execute(conn, "COMMIT;", nil); err != nil {
		return fmt.Errorf("commit bracket groups transaction: %w", err)
	}
	committed = true
	return nil
}

// GetBracketGroup returns the bracket group assignment for a file.
func (source *Database) GetBracketGroup(id ImageId) (BracketGroup, bool) {
	conn := source.pool.Get(context.TODO())
	defer source.pool.Put(conn)

	stmt := conn.Prep(`
		SELECT group_id, leader_id, member_index, member_count, ev, complete, kind,
			(SELECT MAX(ev) - MIN(ev) FROM bracket_groups AS g2 WHERE g2.group_id = bracket_groups.group_id)
		FROM bracket_groups
		WHERE file_id = ?;`)
	defer stmt.Reset()

	stmt.BindInt64(1, int64(id))
	exists, err := stmt.Step()
	if err != nil || !exists {
		return BracketGroup{}, false
	}

	return BracketGroup{
		GroupId:     stmt.ColumnText(0),
		LeaderId:    ImageId(stmt.ColumnInt64(1)),
		MemberIndex: stmt.ColumnInt(2),
		MemberCount: stmt.ColumnInt(3),
		EV:          stmt.ColumnFloat(4),
		EVSpan:      stmt.ColumnFloat(7),
		Complete:    stmt.ColumnInt(5) != 0,
		Kind:        stmt.ColumnText(6),
	}, true
}

// GetBracketMembers returns all files in a bracket group, ordered by their
// position within the set.
func (source *Database) GetBracketMembers(groupId string) []BracketMember {
	conn := source.pool.Get(context.TODO())
	defer source.pool.Put(conn)

	stmt := conn.Prep(`
		SELECT bracket_groups.file_id, prefix.str || infos.filename,
			bracket_groups.member_index, bracket_groups.ev
		FROM bracket_groups
		JOIN infos ON infos.id = bracket_groups.file_id
		JOIN prefix ON prefix.id = infos.path_prefix_id
		WHERE bracket_groups.group_id = ?
		ORDER BY bracket_groups.member_index ASC;`)
	defer stmt.Reset()

	stmt.BindText(1, groupId)

	members := make([]BracketMember, 0, 8)
	for {
		exists, err := stmt.Step()
		if err != nil {
			log.Printf("unable to list bracket members for %s: %v", groupId, err)
			return members
		}
		if !exists {
			return members
		}
		members = append(members, BracketMember{
			Id:          ImageId(stmt.ColumnInt64(0)),
			Path:        stmt.ColumnText(1),
			MemberIndex: stmt.ColumnInt(2),
			EV:          stmt.ColumnFloat(3),
		})
	}
}

// GetBracketGroupLeader returns the leader id for a group id.
func (source *Database) GetBracketGroupLeader(groupId string) (ImageId, bool) {
	conn := source.pool.Get(context.TODO())
	defer source.pool.Put(conn)

	stmt := conn.Prep(`
		SELECT leader_id
		FROM bracket_groups
		WHERE group_id = ?
		LIMIT 1;`)
	defer stmt.Reset()
	stmt.BindText(1, groupId)
	exists, err := stmt.Step()
	if err != nil || !exists {
		return 0, false
	}
	return ImageId(stmt.ColumnInt64(0)), true
}
