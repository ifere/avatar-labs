// Package errors holds the gateway's typed errors.
package errors

// Refusal is a call turned away, with the words the page is shown.
type Refusal struct{ Message string }

func (r Refusal) Error() string { return r.Message }

// Dropped is a call ended before it began with nothing to tell the page.
type Dropped struct{ Reason string }

func (d Dropped) Error() string { return d.Reason }
