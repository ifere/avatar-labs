// Package errors holds the gateway's typed errors.
package errors

// Refusal is a call turned away, with the words the page is shown.
type Refusal struct{ Message string }

func (r Refusal) Error() string { return r.Message }

// Dropped is a call ended before it began with nothing to tell the page.
type Dropped struct{ Reason string }

func (d Dropped) Error() string { return d.Reason }

// NotFound is something asked for by ID that does not exist.
type NotFound struct{ What string }

func (n NotFound) Error() string { return "no such " + n.What }

// Conflict is an action the thing it is asked of cannot do right now.
type Conflict struct{ Message string }

func (c Conflict) Error() string { return c.Message }
