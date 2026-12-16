package desktopclient

import (
	"errors"
	"net/http"
	"path/filepath"
)

type ConnectionTransport struct {
	Base http.RoundTripper
	Id   string
}

func (t ConnectionTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	copy := r.Clone(r.Context())
	copy.Header.Set(ConnectionHeader, t.Id)
	return t.Base.RoundTrip(copy)
}

func (t ConnectionTransport) CloseIdleConnections() {
	if closer, ok := t.Base.(interface{ CloseIdleConnections() }); ok {
		closer.CloseIdleConnections()
	}
}

// A native picker captures the connection before the user selects a file.
// Matching it here prevents a slow picker from sending that file to a newly
// selected server. Native calls from old local builds may omit it only locally.
func (c *Controller) BindConnection(expected string) (ClientContext, error) {
	var current ClientContext
	status, err := c.Call("GET", "/api/client/context", nil, &current)
	if err == nil && status == http.StatusNotFound && expected == "" {
		return ClientContext{Mode: "local", ConnectionID: "local"}, nil
	}
	if err != nil || status != http.StatusOK {
		return current, errors.New("无法核对当前文件传递连接")
	}
	if current.DesktopGateway && (expected == "" || current.Mode == "none") {
		return current, errors.New("请先选择工作环境，再重新进行文件操作")
	}
	if current.Mode == "remote" && (expected == "" || current.State.State != "connected") {
		return current, errors.New("远程连接不可用，请重新连接后选择文件")
	}
	if expected != "" && expected != current.ConnectionID {
		return current, errors.New("连接已经切换，请在当前主机重新选择文件")
	}
	c.ConnectionID = current.ConnectionID
	c.HTTP.Transport = ConnectionTransport{Base: c.HTTP.Transport, Id: current.ConnectionID}
	return current, nil
}

func ClientDownloadProfile(profile string, current ClientContext) (string, error) {
	if current.Mode != "remote" {
		return profile, nil
	}
	if !RemoteInstanceID.MatchString(current.InstanceID) {
		return "", errors.New("远程实例身份无效")
	}
	return filepath.Join(profile, "remote-downloads", current.InstanceID), nil
}
