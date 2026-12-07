package connpicker

import (
	"strconv"

	"github.com/allanmedeiros71/vanitas/internal/conn"
)

// fieldID names a field of the connection form.
type fieldID int

const (
	fName fieldID = iota
	fDriver
	fHost
	fPort
	fUser
	fPassword
	fDatabase
	fSSLMode
	fPasswordCommand
	fFile
	fReadOnly
	fProduction
	fColor
	fieldCount
)

// fieldKind says how a field is edited.
type fieldKind int

const (
	kindText fieldKind = iota
	kindChoice
	kindCheck
)

// labels are the texts shown left of each field, indexed by fieldID.
var labels = [fieldCount]string{
	fName: "Name", fDriver: "Driver", fHost: "Host", fPort: "Port", fUser: "User",
	fPassword: "Password", fDatabase: "Database", fSSLMode: "SSL mode",
	fPasswordCommand: "Password command", fFile: "File",
	fReadOnly: "Read only", fProduction: "Production", fColor: "Color",
}

// Choices of the two choice fields.
var (
	drivers  = []string{"postgres", "mysql", "sqlite"}
	sslModes = []string{"disable", "allow", "prefer", "require", "verify-ca", "verify-full"}
)

// defaultHost and defaultSSLMode are the values of a new connection.
const (
	defaultHost    = "localhost"
	defaultSSLMode = "prefer"
)

// kindOf returns how a field is edited.
func kindOf(f fieldID) fieldKind {
	switch f {
	case fDriver, fSSLMode:
		return kindChoice
	case fReadOnly, fProduction:
		return kindCheck
	}
	return kindText
}

// fieldsFor lists the visible fields of a driver, in order.
func fieldsFor(driver string) []fieldID {
	out := []fieldID{fName, fDriver}
	if driver == "sqlite" {
		out = append(out, fFile)
	} else {
		out = append(out, fHost, fPort, fUser, fPassword, fDatabase)
		if driver == "postgres" {
			out = append(out, fSSLMode)
		}
		out = append(out, fPasswordCommand)
	}
	return append(out, fReadOnly, fProduction, fColor)
}

// portText is the port as shown: a stored 0 is an empty field.
func portText(port int) string {
	if port == 0 {
		return ""
	}
	return strconv.Itoa(port)
}

// defaultPortText is the port a driver starts with, empty when it has none.
func defaultPortText(driver string) string { return portText(conn.DefaultPort(driver)) }

// fieldOfError maps the field name of a conn.FieldError to a form field.
func fieldOfError(name string) (fieldID, bool) {
	id, ok := errorFields[name]
	return id, ok
}

// errorFields are the field names conn.Validate reports.
var errorFields = map[string]fieldID{
	"name": fName, "driver": fDriver, "host": fHost, "port": fPort, "path": fFile, "color": fColor,
}
