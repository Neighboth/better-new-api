package service

// PreflightUploadsStorage checks the real create/write/remove rights of the
// shared uploads/videos tree as the runtime user. It does not rename files or
// change existing ownership/permissions.
func PreflightUploadsStorage() error {
	return EnsureWritableStorageDir("uploads/videos")
}
