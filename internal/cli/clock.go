package cli

import "time"

// nowUTC is a seam for the logger's timestamp (tests override it).
var nowUTC = func() time.Time { return time.Now().UTC() }
