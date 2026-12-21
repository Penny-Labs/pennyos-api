//go:build e2e

package e2e_test

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func TestE2E(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "PennyOS End-to-End Suite")
}

var _ = Describe("API container", func() {
	It("becomes ready after applying PostgreSQL migrations", func(ctx SpecContext) {
		image := requireEnv("PENNYOS_E2E_IMAGE")
		network := requireEnv("PENNYOS_E2E_NETWORK")
		adminURL := requireEnv("PENNYOS_TEST_DATABASE_URL")
		runtimeURL, err := url.Parse(adminURL)
		Expect(err).NotTo(HaveOccurred())
		runtimePassword := os.Getenv("PENNYOS_TEST_RUNTIME_PASSWORD")
		if runtimePassword == "" {
			runtimePassword = "pennyos_runtime_e2e"
		}
		runtimeURL.User = url.UserPassword("pennyos_runtime", runtimePassword)
		GinkgoT().Setenv("PENNYOS_DATABASE_URL", adminURL)
		runDockerWithInput(ctx, strings.NewReader(runtimePassword+"\n"), "run", "--rm", "-i", "--pull=never", "--network", network,
			"--env", "PENNYOS_DATABASE_URL", image, "migrate", "provision-runtime")

		container := runDocker(ctx, "run", "--detach", "--pull=never", "--network", network,
			"--publish", "127.0.0.1::8080", "--env", "PENNYOS_DATABASE_URL="+runtimeURL.String(),
			"--env", "PENNYOS_SECRET_KEY="+strings.Repeat("03", 32), image, "serve")
		DeferCleanup(func(ctx SpecContext) {
			if CurrentSpecReport().Failed() {
				logs, _ := exec.CommandContext(ctx, "docker", "logs", container).CombinedOutput()
				GinkgoWriter.Printf("API container logs\n%s", logs)
			}
			runDocker(ctx, "rm", "--force", container)
		}, NodeTimeout(15*time.Second))

		baseURL := "http://" + runDocker(ctx, "port", container, "8080/tcp")
		client := &http.Client{Timeout: 4 * time.Second}
		expectProbe := func(g Gomega, path string, status int, body string) {
			request, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+path, nil)
			g.Expect(err).NotTo(HaveOccurred())
			response, err := client.Do(request)
			g.Expect(err).NotTo(HaveOccurred())
			defer response.Body.Close()
			g.Expect(response.StatusCode).To(Equal(status), "%s status", path)
			content, err := io.ReadAll(response.Body)
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(string(content)).To(Equal(body), "%s body", path)
		}

		By("waiting for the API to become live")
		Eventually(ctx, func(g Gomega) {
			expectProbe(g, "/healthz", http.StatusOK, "OK")
		}).WithTimeout(20 * time.Second).WithPolling(200 * time.Millisecond).Should(Succeed())

		By("checking readiness before applying migrations")
		expectProbe(Default, "/readyz", http.StatusServiceUnavailable, "NOT READY")

		By("applying migrations from the API image")
		runDocker(ctx, "run", "--rm", "--pull=never", "--network", network,
			"--env", "PENNYOS_DATABASE_URL", image, "migrate", "up")

		By("checking readiness on the same running API")
		expectProbe(Default, "/readyz", http.StatusOK, "OK")
	}, SpecTimeout(2*time.Minute))
})

func requireEnv(name string) string {
	GinkgoHelper()
	value := os.Getenv(name)
	Expect(value).NotTo(BeEmpty(), "set %s to run the end-to-end suite", name)
	return value
}

func runDocker(ctx context.Context, args ...string) string {
	GinkgoHelper()
	return runDockerWithInput(ctx, nil, args...)
}

func runDockerWithInput(ctx context.Context, input io.Reader, args ...string) string {
	GinkgoHelper()
	var stderr bytes.Buffer
	command := exec.CommandContext(ctx, "docker", args...)
	command.Stdin = input
	command.Stderr = &stderr
	output, err := command.Output()
	Expect(err).NotTo(HaveOccurred(), "docker %s\n%s%s", args[0], output, stderr.String())
	return strings.TrimSpace(string(output))
}
