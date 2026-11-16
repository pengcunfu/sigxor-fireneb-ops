// Package sshutil holds the SSH authentication and dialing helpers shared by
// the browser terminal, the remote agent installer and the desktop reverse
// tunnel.
package sshutil

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"time"

	"golang.org/x/crypto/ssh"
)

// AuthMethods builds the auth chain for one host. A password also answers
// keyboard-interactive prompts because some servers disable the plain
// "password" method.
func AuthMethods(password, privateKey string) ([]ssh.AuthMethod, error) {
	var auths []ssh.AuthMethod
	if password != "" {
		auths = append(auths, ssh.Password(password))
		auths = append(auths, ssh.KeyboardInteractive(func(_, _ string, questions []string, _ []bool) ([]string, error) {
			answers := make([]string, len(questions))
			for i := range answers {
				answers[i] = password
			}
			return answers, nil
		}))
	}
	if privateKey != "" {
		signer, err := ssh.ParsePrivateKey([]byte(privateKey))
		if err != nil {
			if _, ok := err.(*ssh.PassphraseMissingError); ok {
				return nil, errors.New("SSH 私钥受口令保护，暂不支持远程安装")
			}
			return nil, fmt.Errorf("解析 SSH 私钥失败: %w", err)
		}
		auths = append(auths, ssh.PublicKeys(signer))
	}
	if len(auths) == 0 {
		return nil, errors.New("该服务器没有可用的 SSH 密码或私钥")
	}
	return auths, nil
}

// Dial opens a client connection with the platform's current trust model
// (host keys are not pinned yet).
func Dial(host string, port int, user, password, privateKey string, timeout time.Duration) (*ssh.Client, error) {
	auths, err := AuthMethods(password, privateKey)
	if err != nil {
		return nil, err
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	return ssh.Dial("tcp", addr, &ssh.ClientConfig{
		User:            user,
		Auth:            auths,
		Timeout:         timeout,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	})
}
