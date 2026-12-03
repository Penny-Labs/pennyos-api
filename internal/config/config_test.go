package config_test

import (
	"os"
	"testing"

	"github.com/onsi/ginkgo/v2"
	"github.com/onsi/gomega"
	"github.com/penny-labs/pennyos-api/internal/config"
)

const (
	httpAddrEnv = "PENNYOS_HTTP_ADDR"
	dotenvAddr  = "127.0.0.1:8081"
	defaultAddr = "127.0.0.1:8080"
)

func TestConfig(t *testing.T) {
	gomega.RegisterFailHandler(ginkgo.Fail)
	ginkgo.RunSpecs(t, "PennyOS API Config Suite")
}

var _ = ginkgo.Describe("Load", func() {
	ginkgo.BeforeEach(func() {
		test := ginkgo.GinkgoT()
		test.Chdir(test.TempDir())
		test.Setenv(httpAddrEnv, "")
		gomega.Expect(os.Unsetenv(httpAddrEnv)).To(gomega.Succeed())
	})

	ginkgo.It("uses the default when .env and the process variable are absent", func() {
		cfg, err := config.Load()
		gomega.Expect(err).NotTo(gomega.HaveOccurred())
		gomega.Expect(cfg.HTTPAddr).To(gomega.Equal(defaultAddr))
	})

	ginkgo.It("loads the address from .env", func() {
		writeDotenv(httpAddrEnv + "=" + dotenvAddr + "\n")

		cfg, err := config.Load()
		gomega.Expect(err).NotTo(gomega.HaveOccurred())
		gomega.Expect(cfg.HTTPAddr).To(gomega.Equal(dotenvAddr))
	})

	ginkgo.DescribeTable("resolves the process variable before .env",
		func(value, expected string) {
			writeDotenv(httpAddrEnv + "=" + dotenvAddr + "\n")
			ginkgo.GinkgoT().Setenv(httpAddrEnv, value)

			cfg, err := config.Load()
			gomega.Expect(err).NotTo(gomega.HaveOccurred())
			gomega.Expect(cfg.HTTPAddr).To(gomega.Equal(expected))
		},
		ginkgo.Entry("explicit override", "127.0.0.1:8082", "127.0.0.1:8082"),
		ginkgo.Entry("explicit reset", "", defaultAddr),
	)

	ginkgo.It("uses the default for an empty .env value", func() {
		writeDotenv(httpAddrEnv + "=\n")

		cfg, err := config.Load()
		gomega.Expect(err).NotTo(gomega.HaveOccurred())
		gomega.Expect(cfg.HTTPAddr).To(gomega.Equal(defaultAddr))
	})

	ginkgo.DescribeTable("accepts listen address formats",
		func(addr string) {
			ginkgo.GinkgoT().Setenv(httpAddrEnv, addr)

			cfg, err := config.Load()
			gomega.Expect(err).NotTo(gomega.HaveOccurred())
			gomega.Expect(cfg.HTTPAddr).To(gomega.Equal(addr))
		},
		ginkgo.Entry("wildcard bind", ":8080"),
		ginkgo.Entry("IPv6 loopback", "[::1]:8080"),
	)

	ginkgo.It("rejects a malformed address without echoing its value", func() {
		const invalid = "invalid-address-marker"
		ginkgo.GinkgoT().Setenv(httpAddrEnv, invalid)

		_, err := config.Load()
		gomega.Expect(err).To(gomega.MatchError(gomega.ContainSubstring(httpAddrEnv)))
		gomega.Expect(err).NotTo(gomega.MatchError(gomega.ContainSubstring(invalid)))
	})

	ginkgo.It("rejects malformed .env syntax without exposing its contents", func() {
		const sensitive = "private-test-marker"
		writeDotenv(httpAddrEnv + "=\"" + sensitive + "\n")

		_, err := config.Load()
		gomega.Expect(err).To(gomega.MatchError(gomega.ContainSubstring(".env")))
		gomega.Expect(err).NotTo(gomega.MatchError(gomega.ContainSubstring(sensitive)))
	})

	ginkgo.It("reports when .env cannot be read", func() {
		gomega.Expect(os.Mkdir(".env", 0o700)).To(gomega.Succeed())

		_, err := config.Load()
		gomega.Expect(err).To(gomega.MatchError(gomega.ContainSubstring(".env")))
	})
})

func writeDotenv(contents string) {
	ginkgo.GinkgoHelper()
	gomega.Expect(os.WriteFile(".env", []byte(contents), 0o600)).To(gomega.Succeed())
}
