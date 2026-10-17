package stdlib

const (
	DBErrOpenFailed       = "db_open_failed"
	DBErrQueryFailed      = "db_query_failed"
	DBErrExecFailed       = "db_exec_failed"
	DBErrParamMismatch    = "db_param_mismatch"
	DBErrMultipleRows     = "db_multiple_rows"
	DBErrClosed           = "db_closed"
	DBErrTxDone           = "db_tx_done"
	DBErrTxFailed         = "db_tx_failed"
	DBErrTransactionPanic = "db_transaction_panic"
	DBErrBusy             = "db_busy"
	DBErrAuthFailed       = "db_auth_failed"
	DBErrConnLost         = "db_conn_lost"
	DBErrTxConflict       = "db_tx_conflict"
)

type DBError struct {
	Kind    string
	Message string
}

func (e *DBError) Error() string { return e.Kind + ": " + e.Message }

func dbErr(kind, message string) *DBError {
	return &DBError{Kind: kind, Message: message}
}
