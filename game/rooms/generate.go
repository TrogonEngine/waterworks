package rooms

// The batches reproduce the M3 greybox geometry in generated/. Those
// snapshots have no sidecars and do not participate in the build. Since
// M4a the editable .scene files and their .meta files own the level.
// Regenerating a snapshot must never change or reject an editor save.
//
//go:generate go run ../internal/gen
