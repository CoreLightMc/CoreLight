// Package advice knows what helps against common errors that the administrator of a server can do something about.
package advice

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io/fs"
	"net"
	"strings"

	"github.com/go-sql-driver/mysql"
)

// For says what to do about an error, or "" if that isn't known.
func For(err error) string {
	if err == nil {
		return ""
	}
	var m *mysql.MySQLError
	if errors.As(err, &m) {
		switch m.Number {
		case 1044, 1045, 1698:
			return "MySQL doesn't accept the user or password. Check mysql in corelight.yml, and whether that user may connect from this computer."
		case 1049:
			return "that database doesn't exist. Create it, or correct its name under mysql in corelight.yml."
		case 1040, 1203:
			return "MySQL has too many connections. Lower max-connections under mysql in corelight.yml, or raise the limit of MySQL."
		case 1142, 1143, 1227:
			return "the MySQL user isn't allowed to do that. Give the user the rights for this database."
		case 1114, 1021, 3:
			return "the disk of the MySQL server is full."
		}
		return ""
	}
	text := strings.ToLower(err.Error())
	has := func(parts ...string) bool {
		for _, p := range parts {
			if strings.Contains(text, p) {
				return true
			}
		}
		return false
	}
	var dns *net.DNSError
	switch kind := system(err); {
	case kind == diskFull || has("no space left on device", "not enough space on the disk", "disk quota exceeded"):
		return "THE DISK IS FULL. Delete something or get more space; what couldn't be saved stays in memory and is tried again. Don't end the server before that."
	case kind == portUsed || has("address already in use", "only one usage of each socket address"):
		return "another program already uses this port, most probably a CoreLight that still runs. Stop that one, or choose another server-port in server.properties."
	case has("can't assign requested address", "cannot assign requested address", "requested address is not valid"):
		return "this computer doesn't have the address in server-ip. Leave server-ip empty (or 0.0.0.0) in server.properties."
	case kind == noMemory || has("cannot allocate memory", "paging file is too small", "signal: killed"):
		return "THERE IS NO MEMORY LEFT. Give the server more memory, or close other programs."
	case kind == manyFiles || has("too many open files"):
		return "the system doesn't let the server open more files. Raise the limit (ulimit -n 65535)."
	case kind == readOnly || has("read-only file system"):
		return "the disk can only be read. After a fault of the disk, Linux does that by itself: look into the log of the system (dmesg)."
	case kind == damaged || has("input/output error", "data error (cyclic redundancy check)"):
		return "the disk has a fault. Make a backup now and check the disk."
	case kind == inUse || has("being used by another process", "resource temporarily unavailable"):
		return "another program uses this file, such as a second CoreLight with the same folder, an editor or a backup. Close that one."
	case errors.Is(err, fs.ErrPermission) || has("permission denied", "access is denied"):
		return "the user that runs the server may not use this file or port. Give that user the rights for the whole folder of the server."
	case has("noauth", "wrongpass", "invalid password", "invalid username-password"):
		return "Redis doesn't accept the user or password. Check redis in corelight.yml."
	case kind == refused || has("connection refused", "actively refused"):
		return "nothing answers at that address. Check whether that server runs (MySQL, Redis), and its host and port in corelight.yml."
	case errors.As(err, &dns):
		return "the name " + dns.Name + " isn't known. Check how it's written and whether this computer has internet."
	case has("no route to host", "network is unreachable", "unreachable network", "unreachable host"):
		return "this computer can't reach that address. Check the network."
	case certificate(err):
		return "the certificate of the other side isn't accepted. Check the clock of this computer and the tls setting."
	case has("level.dat"):
		return "the file level.dat of this world is damaged. Put it back from a backup. If there is a level.dat_old next to it, a copy of that one with the name level.dat helps too."
	case has("open world ") && has("corrupt", "missing", "manifest"):
		return "the database of this world is damaged, or files of its folder db are missing. Copy the folder of the world to another place first, and then put back a backup."
	case errors.As(err, new(*json.SyntaxError)):
		return "the file isn't correct JSON: a quote, a comma or a bracket is missing, or there's one too many. If it's empty or cut off, put back a backup, or delete it to begin with a new one."
	case has("yaml: "):
		return "the file isn't correct YAML. Look at the line that is named: the spaces at its beginning must fit, there must be no tabs, and text with special characters needs quotes."
	case errors.Is(err, context.DeadlineExceeded) || has("i/o timeout", "deadline exceeded"):
		return "the other side didn't answer in time. It's overloaded, not reachable, or something between blocks the connection."
	}
	return ""
}

func certificate(err error) bool {
	var unknown x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	var host x509.HostnameError
	return errors.As(err, &unknown) || errors.As(err, &invalid) || errors.As(err, &host)
}

type kind int

const (
	other kind = iota
	diskFull
	portUsed
	noMemory
	manyFiles
	readOnly
	damaged
	inUse
	refused
)
