//go:build !windows

package app

import (
	"bufio"
	"fmt"
	"github.com/Capellaf/gmkeep-client/internal/i18n"
	"os"
	"strings"
)

// acquireInstance is a variable outside Windows so tests can play a reading already running.
var acquireInstance = func() (release func(), ok bool) { return func() {}, true }

func acquireTray() (release func(), ok bool) { return func() {}, true }

func listenCheck() (check <-chan struct{}, stop func()) { return nil, func() {} }

var signalCheck = func() {}

// NewUI returns a console UI (outside Windows, for development only).
func NewUI() UI { return consoleUI{} }

type consoleUI struct{}

func (consoleUI) AskPairCode(prompt, helpURL string) (string, bool) {
	fmt.Println(prompt)
	fmt.Println(helpURL)
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(line), true
}

func (consoleUI) Info(msg string)  { fmt.Println(msg) }
func (consoleUI) Error(msg string) { fmt.Fprintln(os.Stderr, msg) }

func (consoleUI) StartTray(tip string, onStop func()) (Tray, error) {
	fmt.Println(tip + " " + i18n.T("consoleStop"))
	go func() {
		bufio.NewReader(os.Stdin).ReadString('\n')
		onStop()
	}()
	return consoleTray{}, nil
}

func (u consoleUI) StartIdleTray(tip string, onExit func()) (Tray, error) {
	return u.StartTray(tip, onExit)
}

type consoleTray struct{}

func (consoleTray) SetTip(tip string)        { fmt.Println(tip) }
func (consoleTray) Notify(title, msg string) { fmt.Println(title + ": " + msg) }
func (consoleTray) Close()                   {}
