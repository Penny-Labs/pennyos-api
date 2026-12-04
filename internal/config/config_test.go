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
	databaseEnv = "PENNYOS_DATABASE_URL"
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
		for _, key := range []string{httpAddrEnv, databaseEnv} {
			test.Setenv(key, "")
			gomega.Expect(os.Unsetenv(key)).To(gomega.Succeed())
		}
	})

	ginkgo.It("uses the default when .env and the process variable are absent", func() {
		cfg, err := config.Load()
		gomega.Expect(err).NotTo(gomega.HaveOccurred())
		gomega.Expect(cfg.HTTPAddr).To(gomega.Equal(defaultAddr))
		gomega.Expect(cfg.Database).To(gomega.BeNil())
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

	ginkgo.It("loads an optional PostgreSQL URL from .env and allows environment overrides", func() {
		writeDotenv(databaseEnv + "=postgres://demo@127.0.0.1:55432/from_file?sslmode=disable\n")
		cfg, err := config.Load()
		gomega.Expect(err).NotTo(gomega.HaveOccurred())
		gomega.Expect(cfg.Database).NotTo(gomega.BeNil())
		gomega.Expect(cfg.Database.ConnConfig.Database).To(gomega.Equal("from_file"))

		ginkgo.GinkgoT().Setenv(databaseEnv, "postgresql://demo@127.0.0.1:55432/from_env?sslmode=disable")
		cfg, err = config.Load()
		gomega.Expect(err).NotTo(gomega.HaveOccurred())
		gomega.Expect(cfg.Database).NotTo(gomega.BeNil())
		gomega.Expect(cfg.Database.ConnConfig.Database).To(gomega.Equal("from_env"))
	})

	ginkgo.It("leaves the database unconfigured for an empty environment override", func() {
		writeDotenv(databaseEnv + "=postgres://demo@127.0.0.1:55432/pennyos?sslmode=disable\n")
		ginkgo.GinkgoT().Setenv(databaseEnv, "")
		cfg, err := config.Load()
		gomega.Expect(err).NotTo(gomega.HaveOccurred())
		gomega.Expect(cfg.Database).To(gomega.BeNil())
	})

	ginkgo.DescribeTable("rejects invalid PostgreSQL URLs without exposing credentials",
		func(value string) {
			ginkgo.GinkgoT().Setenv(databaseEnv, value)
			_, err := config.Load()
			gomega.Expect(err).To(gomega.MatchError(gomega.ContainSubstring(databaseEnv)))
			gomega.Expect(err).NotTo(gomega.MatchError(gomega.ContainSubstring("private-marker")))
		},
		ginkgo.Entry("wrong scheme", "https://demo:private-marker@localhost/pennyos"),
		ginkgo.Entry("missing host", "postgres://demo:private-marker@/pennyos"),
		ginkgo.Entry("missing database", "postgres://demo:private-marker@localhost/"),
		ginkgo.Entry("database cleared by a query parameter", "postgres://demo:private-marker@localhost/pennyos?dbname="),
		ginkgo.Entry("invalid port", "postgres://demo:private-marker@localhost:99999/pennyos"),
	)
})

func writeDotenv(contents string) {
	ginkgo.GinkgoHelper()
	gomega.Expect(os.WriteFile(".env", []byte(contents), 0o600)).To(gomega.Succeed())
}
