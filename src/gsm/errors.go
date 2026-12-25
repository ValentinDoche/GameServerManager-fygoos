package gsm

import (
	"net/http"

	"gameservermanager-fygoos/gsm/wire"
)

// Codes that only this side gives. The others come from the broker, see wire.
const (
	CodeForbidden     wire.Code = "forbidden"
	CodeMissingHeader wire.Code = "missing_header"
	CodeBadOrigin     wire.Code = "bad_origin"
	CodeBadName       wire.Code = "bad_name"
	CodeNoBroker      wire.Code = "broker_unavailable"
	CodeViewers       wire.Code = "too_many_viewers"
)

// messages is the only place with the status and the sentence of a code.
var messages = map[wire.Code]struct {
	status int
	text   string
}{
	wire.CodeBadRequest:     {http.StatusBadRequest, "Bad request."},
	CodeForbidden:           {http.StatusForbidden, "Open Game Server Manager from the FygoOS desktop, as an admin."},
	CodeBadOrigin:           {http.StatusForbidden, "This request does not come from the page of the app."},
	CodeNoBroker:            {http.StatusServiceUnavailable, "The service that runs the servers does not answer. Restart Game Server Manager from the App Center."},
	CodeViewers:             {http.StatusServiceUnavailable, "Too many people are reading this console."},
	CodeMissingHeader:       {http.StatusForbidden, "Missing X-Requested-With header."},
	wire.CodeNotFound:       {http.StatusNotFound, "This server does not exist."},
	wire.CodeUnknownGame:    {http.StatusBadRequest, "Unknown game."},
	CodeBadName:             {http.StatusBadRequest, "Invalid name. Use 1 to 40 letters, digits, spaces, dots, dashes or underscores."},
	wire.CodeBadVariable:    {http.StatusBadRequest, "A game setting has an invalid value."},
	wire.CodeBadPort:        {http.StatusBadRequest, "Invalid port. Use a number from 1024 to 65535."},
	wire.CodePortTaken:      {http.StatusConflict, "This port is already in use. Choose another one."},
	wire.CodeBadCPU:         {http.StatusBadRequest, "Invalid CPU limit. Use 0.1 core or more, up to the cores of the NAS."},
	wire.CodeBadMemory:      {http.StatusBadRequest, "Invalid memory limit. It must suit the game and fit in the memory of the NAS."},
	wire.CodeBadDisk:        {http.StatusBadRequest, "Invalid storage limit. It must suit the game and fit in the free space."},
	wire.CodeOverCPU:        {http.StatusConflict, "Not enough cores left: the limits of all your servers together would be more than the NAS has. Lower the CPU limit, or delete a server."},
	wire.CodeOverMemory:     {http.StatusConflict, "Not enough memory left: the limits of all your servers together would be more than the NAS has. Lower the memory limit, or delete a server."},
	wire.CodeInstallMemory:  {http.StatusConflict, "Not enough memory left to install this server: an installation needs more than the game itself. Wait for the other installations to end, or delete a server."},
	wire.CodeOverDisk:       {http.StatusConflict, "Not enough free space left for what your servers may still use. Lower the storage limit, or delete a server."},
	wire.CodeTooMany:        {http.StatusConflict, "There are too many servers. Delete one first."},
	wire.CodeBusy:           {http.StatusServiceUnavailable, "Too many requests at the same time. Try again."},
	wire.CodeDiskFull:       {http.StatusConflict, "The server uses more storage than its limit."},
	wire.CodeBadCommand:     {http.StatusBadRequest, "Invalid command. Send one line of 512 bytes at most."},
	wire.CodeWrongState:     {http.StatusConflict, "Not possible in the current state of the server."},
	wire.CodeMustStop:       {http.StatusConflict, "Stop the server before deleting it."},
	wire.CodeNoEngine:       {http.StatusServiceUnavailable, "Docker is not reachable. Check that it is installed and running."},
	wire.CodeArch:           {http.StatusBadRequest, "This game does not support the processor of this NAS."},
	wire.CodePull:           {http.StatusBadGateway, "The image could not be downloaded. Check the internet connection."},
	wire.CodeInstall:        {http.StatusBadGateway, "The installation failed. See the console."},
	wire.CodeInterrupted:    {http.StatusConflict, "The installation was interrupted. Delete this server and add it again."},
	wire.CodeStart:          {http.StatusBadGateway, "The server could not start. See the log of the app."},
	wire.CodeStop:           {http.StatusBadGateway, "The server could not be stopped. See the log of the app."},
	wire.CodeDelete:         {http.StatusInternalServerError, "The server could not be deleted completely. Delete it again, or see the log of the app."},
	wire.CodeCommandNotSent: {http.StatusBadGateway, "The command could not be sent."},
	wire.CodeInternal:       {http.StatusInternalServerError, "Something went wrong. See the log of the app."},
}
