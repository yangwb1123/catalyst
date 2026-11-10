// Package validationerror owns the stable validation failure shared by placement
// declarations. A single sentinel preserves identity across capability boundaries.
package validationerror

import "errors"

var ErrInvalidRequest = errors.New("invalid device placement dry-run request")
