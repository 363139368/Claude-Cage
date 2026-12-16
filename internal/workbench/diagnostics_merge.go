package workbench

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/Lee-xeo/Claude-Cage/internal/desktopclient"
)

func (s *Server) addDesktopDiagnosticResponse(response *http.Response) error {
	data, err := io.ReadAll(io.LimitReader(response.Body, desktopclient.MaxDiagnosticBundle+1))
	response.Body.Close()
	if err != nil {
		return err
	}
	if int64(len(data)) > desktopclient.MaxDiagnosticBundle {
		return errors.New("诊断包超过允许大小")
	}
	data, err = desktopclient.DiagnosticBundleWithDesktop(data, s.profile)
	if err != nil {
		return err
	}
	response.Body = io.NopCloser(bytes.NewReader(data))
	response.ContentLength = int64(len(data))
	response.Header.Set("Content-Length", strconv.Itoa(len(data)))
	return nil
}
