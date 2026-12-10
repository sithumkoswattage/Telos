package job

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// MaxNameLength is the longest job name allowed, in characters.
const MaxNameLength = 100

// ErrInvalidName is returned when a job name is empty, too long or contains
// line breaks or other control characters.
var ErrInvalidName = errors.New("job name must be 1 to 100 characters on one line")

// Rename changes a job's name (TEL-82), but only if it belongs to userID.
// It returns the name as saved, with spaces at the ends removed.
func Rename(ctx context.Context, db *sql.DB, id, userID, name string) (string, error) {
	if _, err := uuid.Parse(userID); err != nil {
		return "", ErrInvalidUserID
	}
	if _, err := uuid.Parse(id); err != nil {
		return "", ErrInvalidJobID
	}
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > MaxNameLength ||
		strings.ContainsFunc(name, unicode.IsControl) {
		return "", ErrInvalidName
	}

	res, err := db.ExecContext(ctx,
		`UPDATE jobs SET name = $3, updated_at = now() WHERE id = $1 AND user_id = $2`,
		id, userID, name)
	if err != nil {
		return "", err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return "", err
	}
	if n == 0 {
		return "", ErrNotFound
	}
	return name, nil
}
