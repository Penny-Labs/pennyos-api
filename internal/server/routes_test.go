package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestAPI(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "PennyOS API Suite")
}

var _ = Describe("HTTP router", func() {
	var handler http.Handler

	BeforeEach(func() {
		handler = New("127.0.0.1:0", logr.Discard(), nil, nil).httpServer.Handler
	})

	It("serves liveness as plain text", Label("contract"), func() {
		request := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)

		Expect(response.Code).To(Equal(http.StatusOK))
		Expect(response.Header().Get("Content-Type")).To(Equal("text/plain; charset=utf-8"))
		Expect(response.Body.String()).To(Equal("OK"))
		expectOpenAPIResponse(request, response)
	})

	It("reports workspace unavailability without identity configuration", Label("contract"), func() {
		request := httptest.NewRequest(http.MethodGet, "/v1/workspace", nil)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)

		Expect(response.Code).To(Equal(http.StatusServiceUnavailable))
		Expect(response.Body.String()).To(Equal("{\"code\":\"unavailable\"}\n"))
		expectOpenAPIResponse(request, response)
	})

	DescribeTable("rejects unsupported requests",
		func(method, path string, wantStatus int) {
			request := httptest.NewRequest(method, path, nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)

			Expect(response.Code).To(Equal(wantStatus))
		},
		Entry("POST /healthz", http.MethodPost, "/healthz", http.StatusMethodNotAllowed),
		Entry("GET /unknown", http.MethodGet, "/unknown", http.StatusNotFound),
	)

	DescribeTable("reports readiness as plain text",
		Label("contract"),
		func(check func(context.Context) error, status int, body string) {
			handler := New("127.0.0.1:0", logr.Discard(), check, nil).httpServer.Handler
			request := httptest.NewRequest(http.MethodGet, "/readyz", nil)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)

			Expect(response.Code).To(Equal(status))
			Expect(response.Header().Get("Content-Type")).To(Equal("text/plain; charset=utf-8"))
			Expect(response.Body.String()).To(Equal(body))
			expectOpenAPIResponse(request, response)
		},
		Entry("without a database", nil, http.StatusServiceUnavailable, "NOT READY"),
		Entry("with a database failure", func(context.Context) error {
			return errors.New("private failure detail")
		}, http.StatusServiceUnavailable, "NOT READY"),
		Entry("with a ready database", func(ctx context.Context) error {
			deadline, ok := ctx.Deadline()
			Expect(ok).To(BeTrue())
			Expect(time.Until(deadline)).To(BeNumerically("<=", 2*time.Second))
			return nil
		}, http.StatusOK, "OK"),
	)

	It("serves liveness independently of the readiness check", func() {
		check := func(context.Context) error {
			Fail("liveness invoked the database check")
			return nil
		}
		handler := New("127.0.0.1:0", logr.Discard(), check, nil).httpServer.Handler
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/healthz", nil))
		Expect(response.Code).To(Equal(http.StatusOK))
	})
})
