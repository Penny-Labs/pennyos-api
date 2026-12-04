package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/onsi/ginkgo/v2"
	"github.com/onsi/gomega"
)

func TestAPI(t *testing.T) {
	gomega.RegisterFailHandler(ginkgo.Fail)
	ginkgo.RunSpecs(t, "PennyOS API Suite")
}

var _ = ginkgo.Describe("HTTP router", func() {
	var handler http.Handler

	ginkgo.BeforeEach(func() {
		handler = New("127.0.0.1:0", logr.Discard(), nil).httpServer.Handler
	})

	ginkgo.It("serves liveness as plain text", func() {
		request := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)

		gomega.Expect(response.Code).To(gomega.Equal(http.StatusOK))
		gomega.Expect(response.Header().Get("Content-Type")).To(gomega.Equal("text/plain; charset=utf-8"))
		gomega.Expect(response.Body.String()).To(gomega.Equal("OK"))
	})

	ginkgo.DescribeTable("rejects unsupported requests",
		func(method, path string, wantStatus int) {
			request := httptest.NewRequest(method, path, nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)

			gomega.Expect(response.Code).To(gomega.Equal(wantStatus))
		},
		ginkgo.Entry("POST /healthz", http.MethodPost, "/healthz", http.StatusMethodNotAllowed),
		ginkgo.Entry("GET /unknown", http.MethodGet, "/unknown", http.StatusNotFound),
	)

	ginkgo.DescribeTable("reports readiness as plain text",
		func(check func(context.Context) error, status int, body string) {
			handler := New("127.0.0.1:0", logr.Discard(), check).httpServer.Handler
			request := httptest.NewRequest(http.MethodGet, "/readyz", nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)

			gomega.Expect(response.Code).To(gomega.Equal(status))
			gomega.Expect(response.Header().Get("Content-Type")).To(gomega.Equal("text/plain; charset=utf-8"))
			gomega.Expect(response.Body.String()).To(gomega.Equal(body))
		},
		ginkgo.Entry("without a database", nil, http.StatusServiceUnavailable, "NOT READY"),
		ginkgo.Entry("with a database failure", func(context.Context) error {
			return errors.New("private failure detail")
		}, http.StatusServiceUnavailable, "NOT READY"),
		ginkgo.Entry("with a ready database", func(ctx context.Context) error {
			deadline, ok := ctx.Deadline()
			gomega.Expect(ok).To(gomega.BeTrue())
			gomega.Expect(time.Until(deadline)).To(gomega.BeNumerically("<=", 2*time.Second))
			return nil
		}, http.StatusOK, "OK"),
	)

	ginkgo.It("serves liveness independently of the readiness check", func() {
		check := func(context.Context) error {
			ginkgo.Fail("liveness invoked the database check")
			return nil
		}
		handler := New("127.0.0.1:0", logr.Discard(), check).httpServer.Handler
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		gomega.Expect(response.Code).To(gomega.Equal(http.StatusOK))
	})
})
