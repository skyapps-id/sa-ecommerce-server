package utils

import "github.com/google/uuid"

// NewID uses time-ordered UUIDv7, friendlier to B-tree indexes than v4.
func NewID() string {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.NewString()
	}
	return id.String()
}
