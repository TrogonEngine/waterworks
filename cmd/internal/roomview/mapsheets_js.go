package roomview

// The browser build ends before the map room, whose sheets are 154 MB
// unpacked: without an archive they are never loaded.
var mapArchive []byte
