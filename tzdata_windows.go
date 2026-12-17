package main

// Windows has no IANA time zone database; build Go's in for the mini bar's
// extra clocks (about 450 KB).
import _ "time/tzdata"
