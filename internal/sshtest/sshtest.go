// Package sshtest runs a throwaway SSH server with SFTP for tests. It also
// runs commands with sh, like a seedbox that gives the account a shell.
package sshtest

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"os/exec"
	"strconv"
	"sync/atomic"
	"testing"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// Password is the password the server accepts.
const Password = "pw"

// NoShell makes servers started from now on refuse commands, like an
// SFTP-only account. Tests that set it must not run in parallel.
var NoShell atomic.Bool

// Serve starts a server with SFTP rooted at the real file system. It
// accepts Password and the given public key, and stops when the test ends.
func Serve(t testing.TB, allowed ssh.PublicKey) (host string, port int, hostKey ssh.PublicKey) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(_ ssh.ConnMetadata, pw []byte) (*ssh.Permissions, error) {
			if string(pw) == Password {
				return nil, nil
			}
			return nil, errors.New("wrong password")
		},
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if allowed != nil && string(key.Marshal()) == string(allowed.Marshal()) {
				return nil, nil
			}
			return nil, errors.New("unknown key")
		},
	}
	cfg.AddHostKey(signer)

	noShell := NoShell.Load()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				_, chans, reqs, err := ssh.NewServerConn(conn, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for ch := range chans {
					if ch.ChannelType() != "session" {
						_ = ch.Reject(ssh.UnknownChannelType, "")
						continue
					}
					channel, requests, _ := ch.Accept()
					go func() {
						for req := range requests {
							switch {
							case req.Type == "subsystem" && string(req.Payload[4:]) == "sftp":
								_ = req.Reply(true, nil)
								go func() {
									server, err := sftp.NewServer(channel)
									if err == nil {
										_ = server.Serve()
									}
									channel.Close()
								}()
							case req.Type == "exec" && !noShell:
								var msg struct{ Command string }
								if ssh.Unmarshal(req.Payload, &msg) != nil {
									_ = req.Reply(false, nil)
									continue
								}
								_ = req.Reply(true, nil)
								go func() {
									cmd := exec.Command("sh", "-c", msg.Command)
									cmd.Stdout, cmd.Stderr = channel, channel.Stderr()
									status := uint32(0)
									if err := cmd.Run(); err != nil {
										status = 1
										var exit *exec.ExitError
										if errors.As(err, &exit) {
											status = uint32(exit.ExitCode())
										}
									}
									_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
									channel.Close()
								}()
							default:
								_ = req.Reply(false, nil)
							}
						}
					}()
				}
			}()
		}
	}()
	h, p, _ := net.SplitHostPort(ln.Addr().String())
	port, _ = strconv.Atoi(p)
	return h, port, signer.PublicKey()
}
