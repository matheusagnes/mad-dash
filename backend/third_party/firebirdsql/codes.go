package firebirdsql

// This file is of mad-dash, and not of the driver: see README.md.

const iscLogin = 335544472

// errmsgs says in our own words what the errors that a query may meet are. The server only sends
// their numbers, and the names in place of @1.
func errmsgs(code int) string {
	switch code {
	case 335544321:
		return "a number is out of range or a text does not fit"
	case 335544334:
		return "this cannot be converted: \"@1\""
	case 335544336:
		return "deadlock"
	case 335544344:
		return "the server cannot open the file \"@2\""
	case 335544345:
		return "another transaction has the lock"
	case 335544347:
		return "the value of @1 is not valid: @2"
	case 335544352:
		return "no permission for @1 on @2 @3"
	case 335544361:
		return "this transaction only reads"
	case 335544436:
		return "SQL error @1"
	case iscLogin:
		return "the user name or the password is wrong"
	case 335544569:
		return "the query is not valid"
	case 335544578:
		return "there is no such column"
	case 335544580:
		return "there is no such table"
	case 335544634:
		return "unexpected at line @1, column @2"
	case 335544778:
		return "division by zero"
	case 335544794:
		return "the query was cancelled"
	}

	return ""
}

// The server sends both of these since version 2.5.

func gdsToSQLCode(int) int32 { return 0 }

func gdsToSQLState(int) string { return "" }
