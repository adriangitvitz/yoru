package stdlib

// Canonical DB error kinds. These strings are API: the conformance suite
// asserts them exactly, and every DBDriver implementation must map its
// native failures onto this taxonomy so drivers stay substitutable.
const (
	DBErrOpenFailed       = "db_open_failed"       // connection/construction failure
	DBErrQueryFailed      = "db_query_failed"      // malformed or unsupported query
	DBErrExecFailed       = "db_exec_failed"       // malformed or unsupported statement
	DBErrParamMismatch    = "db_param_mismatch"    // placeholder/argument count mismatch
	DBErrMultipleRows     = "db_multiple_rows"     // QueryRow matched more than one row
	DBErrClosed           = "db_closed"            // operation on a closed driver
	DBErrTxDone           = "db_tx_done"           // transaction handle used after completion
	DBErrTxFailed         = "db_tx_failed"         // begin/commit failure
	DBErrTransactionPanic = "db_transaction_panic" // panic inside DB.transaction body
	DBErrBusy             = "db_busy"              // lock/pool contention (SQLITE_BUSY, pool acquire timeout)
	DBErrAuthFailed       = "db_auth_failed"       // authentication rejected by the server
	DBErrConnLost         = "db_conn_lost"         // connection dropped mid-session
	DBErrTxConflict       = "db_tx_conflict"       // serialization failure / deadlock — retryable at app level
)

// DBError is the structured error every DBDriver returns. Kind is one of
// the DBErr* constants; Message carries driver-specific detail.
type DBError struct {
	Kind    string
	Message string
}

func (e *DBError) Error() string { return e.Kind + ": " + e.Message }

// dbErr is shorthand for constructing a *DBError.
func dbErr(kind, message string) *DBError {
	return &DBError{Kind: kind, Message: message}
}
