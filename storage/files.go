package storage

// WriteFileAtomic writes data to path through a temporary file in the same
// folder, so path always holds either its old content or the new one, never a
// partial write. The folder of path must already exist. Any existing file at
// path is replaced.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error
 
// ensureDir creates the folder at path with permission 0700 and returns nil
// when it already exists. It never creates parent folders, so a folder whose
// parent was removed is never brought back.
func ensureDir(path string) error