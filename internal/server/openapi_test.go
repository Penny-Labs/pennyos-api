package server

import (
	"net/http"
	"net/http/httptest"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func expectOpenAPIResponse(request *http.Request, response *httptest.ResponseRecorder) {
	GinkgoHelper()
	spec, err := openapi3.NewLoader().LoadFromFile("../../api/openapi.yaml")
	Expect(err).NotTo(HaveOccurred(), "load the OpenAPI contract")
	ctx := request.Context()
	Expect(spec.Validate(ctx)).To(Succeed(), "validate the OpenAPI contract")

	path := spec.Paths.Value(request.URL.Path)
	Expect(path).NotTo(BeNil(), "document %s", request.URL.Path)
	operation := path.GetOperation(request.Method)
	Expect(operation).NotTo(BeNil(), "document %s %s", request.Method, request.URL.Path)

	input := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{
			Request: request,
			Route: &routers.Route{
				Spec:      spec,
				Path:      request.URL.Path,
				Method:    request.Method,
				PathItem:  path,
				Operation: operation,
			},
		},
		Status:  response.Code,
		Header:  response.Header(),
		Options: &openapi3filter.Options{IncludeResponseStatus: true},
	}
	input.SetBodyBytes(response.Body.Bytes())
	Expect(openapi3filter.ValidateResponse(ctx, input)).To(Succeed(),
		"match the contract for %s %s", request.Method, request.URL.Path)
}
