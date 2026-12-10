package poster

import "errors"

// Record retains the field names and nullable values of the transmitter API.
type Record map[string]any

var ErrNotFound = errors.New("record not found")
