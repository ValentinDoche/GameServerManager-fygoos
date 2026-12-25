package gsm

import (
	"errors"
	"net/http"
)

// Code names an error for the UI. What Go says about it only goes to the log.
type Code string

const (
	CodeBadRequest     Code = "bad_request"
	CodeForbidden      Code = "forbidden"
	CodeMissingHeader  Code = "missing_header"
	CodeNotFound       Code = "not_found"
	CodeUnknownGame    Code = "unknown_template"
	CodeBadName        Code = "bad_name"
	CodeBadVariable    Code = "bad_variable"
	CodeBadPort        Code = "bad_port"
	CodePortTaken      Code = "port_taken"
	CodeBadCPU         Code = "bad_cpu"
	CodeBadMemory      Code = "bad_memory"
	CodeBadDisk        Code = "bad_disk"
	CodeDiskFull       Code = "disk_full"
	CodeBadCommand     Code = "bad_command"
	CodeWrongState     Code = "wrong_state"
	CodeMustStop       Code = "must_stop"
	CodeNoEngine       Code = "engine_unavailable"
	CodeArch           Code = "unsupported_arch"
	CodePull           Code = "pull_failed"
	CodeInstall        Code = "install_failed"
	CodeInterrupted    Code = "install_interrupted"
	CodeStart          Code = "start_failed"
	CodeStop           Code = "stop_failed"
	CodeDelete         Code = "delete_failed"
	CodeCommandNotSent Code = "command_failed"
	CodeInternal       Code = "internal"
)

// messages is the only place with the status and the sentence of a code.
var messages = map[Code]struct {
	status int
	text   string
}{
	CodeBadRequest:     {http.StatusBadRequest, "Bad request."},
	CodeForbidden:      {http.StatusForbidden, "Open Game Server Manager from the FygoOS desktop, as an admin."},
	CodeMissingHeader:  {http.StatusForbidden, "Missing X-Requested-With header."},
	CodeNotFound:       {http.StatusNotFound, "This server does not exist."},
	CodeUnknownGame:    {http.StatusBadRequest, "Unknown game."},
	CodeBadName:        {http.StatusBadRequest, "Invalid name. Use 1 to 40 letters, digits, spaces, dots, dashes or underscores."},
	CodeBadVariable:    {http.StatusBadRequest, "A game setting has an invalid value."},
	CodeBadPort:        {http.StatusBadRequest, "Invalid port. Use a number from 1024 to 65535."},
	CodePortTaken:      {http.StatusConflict, "This port is already in use. Choose another one."},
	CodeBadCPU:         {http.StatusBadRequest, "Invalid CPU limit. Use 0.1 core or more, up to the cores of the NAS."},
	CodeBadMemory:      {http.StatusBadRequest, "Invalid memory limit. It must suit the game and fit in the memory of the NAS."},
	CodeBadDisk:        {http.StatusBadRequest, "Invalid storage limit. It must suit the game and fit in the free space."},
	CodeDiskFull:       {http.StatusConflict, "The server uses more storage than its limit."},
	CodeBadCommand:     {http.StatusBadRequest, "Invalid command. Send one line of 512 bytes at most."},
	CodeWrongState:     {http.StatusConflict, "Not possible in the current state of the server."},
	CodeMustStop:       {http.StatusConflict, "Stop the server before deleting it."},
	CodeNoEngine:       {http.StatusServiceUnavailable, "Docker is not reachable. Check that it is installed and running."},
	CodeArch:           {http.StatusBadRequest, "This game does not support the processor of this NAS."},
	CodePull:           {http.StatusBadGateway, "The image could not be downloaded. Check the internet connection."},
	CodeInstall:        {http.StatusBadGateway, "The installation failed. See the console."},
	CodeInterrupted:    {http.StatusConflict, "The installation was interrupted. Delete this server and add it again."},
	CodeStart:          {http.StatusBadGateway, "The server could not start. See the log of the app."},
	CodeStop:           {http.StatusBadGateway, "The server could not be stopped. See the log of the app."},
	CodeDelete:         {http.StatusInternalServerError, "The server could not be deleted completely. Delete it again, or see the log of the app."},
	CodeCommandNotSent: {http.StatusBadGateway, "The command could not be sent."},
	CodeInternal:       {http.StatusInternalServerError, "Something went wrong. See the log of the app."},
}

// Error is a failure with a code for the UI and a cause for the log.
type Error struct {
	Code  Code
	Cause error
}

func (e *Error) Error() string {
	if e.Cause != nil {
		return string(e.Code) + ": " + e.Cause.Error()
	}
	return string(e.Code)
}

func (e *Error) Unwrap() error { return e.Cause }

func fail(code Code, cause error) *Error { return &Error{code, cause} }

// codeOf returns the code of err; anything without one is internal.
func codeOf(err error) Code {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return CodeInternal
}
