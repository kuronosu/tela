package platform

// UnsavedWindow is a [Window] whose system does something with the news that
// it has changes the user did not save (contract v22, ADR-370). It is
// optional: the caller asks with a type assertion, and does nothing without.
//
// A browser cannot wait for the app's answer to a close request, so its
// backend asks the user before the page is closed, reloaded or left while a
// window has unsaved changes. Linux asks the session to hold a logout while one
// has (the portal's Inhibit, ADR-375), which GNOME does. macOS shows a dot in the
// close button (setDocumentEdited:), and asks the app before a logout with or
// without it (QuitRequestedEvent). Windows holds a logout or a shutdown
// (WM_QUERYENDSESSION, ShutdownBlockReasonCreate) and shows the text of
// StringUnsavedReason, as Linux does.
type UnsavedWindow interface {
	// SetUnsaved tells whether the window has changes that were not saved,
	// which it has not at first and never again once it closes. UI thread.
	SetUnsaved(unsaved bool)
}
