package main

import (
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strconv"
)

// exit is one fake exit: a SOCKS5 server that sends every CONNECT to the
// fake internet from its own loopback source address, which the fake
// internet reads as the exit IP
type exit struct {
	index    int
	source   net.IP
	tlsAddr  string
	httpAddr string
}

func (e exit) serve(listener net.Listener) {
	for {
		connection, err := listener.Accept()
		if err != nil {
			return
		}
		go e.handle(connection)
	}
}

func (e exit) handle(client net.Conn) {
	defer client.Close()
	port, err := socksHandshake(client)
	if err != nil {
		return
	}
	upstream := e.httpAddr
	if port == 443 {
		upstream = e.tlsAddr
	}
	dialer := net.Dialer{LocalAddr: &net.TCPAddr{IP: e.source}}
	server, err := dialer.Dial("tcp", upstream)
	if err != nil {
		_, _ = client.Write([]byte{5, 1, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	defer server.Close()
	if _, err := client.Write([]byte{5, 0, 0, 1, 0, 0, 0, 0, 0, 0}); err != nil {
		return
	}
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(server, client); done <- struct{}{} }()
	go func() { _, _ = io.Copy(client, server); done <- struct{}{} }()
	<-done
}

// socksHandshake reads a no-auth SOCKS5 CONNECT and returns the target port
func socksHandshake(connection net.Conn) (int, error) {
	head := make([]byte, 2)
	if _, err := io.ReadFull(connection, head); err != nil || head[0] != 5 {
		return 0, errors.New("not socks5")
	}
	if _, err := io.ReadFull(connection, make([]byte, head[1])); err != nil {
		return 0, err
	}
	if _, err := connection.Write([]byte{5, 0}); err != nil {
		return 0, err
	}
	request := make([]byte, 4)
	if _, err := io.ReadFull(connection, request); err != nil || request[1] != 1 {
		return 0, errors.New("not connect")
	}
	var skip int
	switch request[3] {
	case 1:
		skip = 4
	case 4:
		skip = 16
	case 3:
		length := make([]byte, 1)
		if _, err := io.ReadFull(connection, length); err != nil {
			return 0, err
		}
		skip = int(length[0])
	default:
		return 0, errors.New("bad address type " + strconv.Itoa(int(request[3])))
	}
	if _, err := io.ReadFull(connection, make([]byte, skip)); err != nil {
		return 0, err
	}
	port := make([]byte, 2)
	if _, err := io.ReadFull(connection, port); err != nil {
		return 0, err
	}
	return int(binary.BigEndian.Uint16(port)), nil
}
