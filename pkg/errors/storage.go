package errors

// ErrStorageFull is returned for a write that would take its owner past a limit
// on what it stores. Writing it again fails the same way until room is made.
var ErrStorageFull = New("storage full")
