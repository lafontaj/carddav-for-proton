package control

import "time"

// Status describes the running service.
type Status struct {
	// Version identifies the program running the service, as
	// version.String() words it.
	Version string `json:"version"`
	// Started is when the running service started.
	Started time.Time `json:"started"`
	// Language is the language chosen in the settings: a two-letter
	// code, or "auto".
	Language string `json:"language"`
	// Note, when set, is what the service waits for, worded for the
	// user.
	Note      string `json:"note,omitempty"`
	Listen    string `json:"listen"`
	TrashDays int    `json:"trash_days"`
	Books     []Book `json:"books"`
}

// Book is one book of the settings, with where it stands in the
// service. State is one of the engine.Book… states; Error, when the book
// is not served, is worded for the user.
type Book struct {
	Slug     string `json:"slug"`
	Name     string `json:"name"`
	Writable bool   `json:"writable"`
	Account  string `json:"account,omitempty"`
	State    string `json:"state"`
	Error    string `json:"error,omitempty"`
	Contacts int    `json:"contacts,omitempty"`
}

// Thunderbird is what to enter in Thunderbird to add the books.
type Thunderbird struct {
	User     string `json:"user"`
	Location string `json:"location"`
	Password string `json:"password"`
}

// LogPage is a run of the service's notes.
type LogPage struct {
	Lines []LogLine `json:"lines"`
}

// WritableRequest turns writing on or off.
type WritableRequest struct {
	On bool `json:"on"`
}

// LogoutResult says what signing out did. Warning, when set, is worded
// for the user.
type LogoutResult struct {
	HadSession      bool   `json:"had_session"`
	ProtonConfirmed bool   `json:"proton_confirmed"`
	Warning         string `json:"warning,omitempty"`
}

// TrashItem is one copy of a deleted contact.
type TrashItem struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	DeletedAt time.Time `json:"deleted_at"`
}

// TrashPage lists a book's trash.
type TrashPage struct {
	Folder string      `json:"folder"`
	Items  []TrashItem `json:"items"`
}

// TrashRemoveRequest names the copies to remove.
type TrashRemoveRequest struct {
	IDs []string `json:"ids"`
}

// TrashRemoveResult lists the copies removed.
type TrashRemoveResult struct {
	Removed []TrashItem `json:"removed"`
}

// TrashEmptyRequest empties a trash; 0 removes every copy.
type TrashEmptyRequest struct {
	OlderThanDays int `json:"older_than_days"`
}

// TrashEmptyResult says how many copies were removed.
type TrashEmptyResult struct {
	Removed int `json:"removed"`
}

// TrashKeepRequest sets after how many days copies are removed; 0 keeps
// them.
type TrashKeepRequest struct {
	Days int `json:"days"`
}

// LoginRequest starts a sign-in for a book.
type LoginRequest struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// The states of a sign-in.
const (
	LoginWaiting   = "waiting"
	LoginDone      = "done"
	LoginFailed    = "failed"
	LoginCancelled = "cancelled"
)

// LoginStatus follows a sign-in. URL is the page to open; Error, when
// the sign-in failed, is worded for the user.
type LoginStatus struct {
	ID       string `json:"id"`
	State    string `json:"state"`
	URL      string `json:"url"`
	Slug     string `json:"slug"`
	Name     string `json:"name,omitempty"`
	Account  string `json:"account,omitempty"`
	Contacts int    `json:"contacts,omitempty"`
	Error    string `json:"error,omitempty"`
}

// ListenRequest changes the address of the service, used from its next
// start.
type ListenRequest struct {
	Listen string `json:"listen"`
}

// LanguageRequest chooses the language: a two-letter code, or "auto".
type LanguageRequest struct {
	Language string `json:"language"`
}
