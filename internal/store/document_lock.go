package store

import "os"

// LockDocument obtains a nonblocking OS lock shared by cooperating AXENRA writers.
// The stable lock file must not be unlinked while another process may use it.
func LockDocument(path string) (*os.File, error) { return acquireLock(path) }
