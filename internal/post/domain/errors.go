package domain

import "errors"

// ErrNotFound means no post has the requested slug.
var ErrNotFound = errors.New("post not found")
