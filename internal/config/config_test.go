package config_test

import (
	"os"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/penny-labs/pennyos-api/internal/config"
)

const (
	httpAddrEnv = "PENNYOS_HTTP_ADDR"
	databaseEnv = "PENNYOS_DATABASE_URL"
	dotenvAddr  = "127.0.0.1:8081"
	defaultAddr = "127.0.0.1:8080"
)

func TestConfig(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "PennyOS API Config Suite")
}

var _ = Describe("Load", func() {
	BeforeEach(func() {
		test := GinkgoT()
		test.Chdir(test.TempDir())
		for _, key := range []string{httpAddrEnv, databaseEnv, "PENNYOS_AUTH_ORIGIN", "PENNYOS_SECRET_KEY"} {
			test.Setenv(key, "")
			Expect(os.Unsetenv(key)).To(Succeed())
		}
	})

	It("uses the default when .env and the process variable are absent", func() {
		cfg, err := config.Load()
		Expect(err).NotTo(HaveOccurred())
		Expect(cfg.HTTPAddr).To(Equal(defaultAddr))
		Expect(cfg.Database).To(BeNil())
		Expect(cfg.AuthOrigin).To(Equal("http://localhost:3000"))
	})

	DescribeTable("rejects unsafe or malformed sign-in origins", func(origin string) {
		GinkgoT().Setenv("PENNYOS_AUTH_ORIGIN", origin)
		_, err := config.Load()
		Expect(err).To(HaveOccurred())
	},
		Entry("HTTP away from localhost", "http://ui.example.test"),
		Entry("a path", "https://ui.example.test/login"),
		Entry("a malformed origin", "://"),
		Entry("user information", "https://user@ui.example.test"),
	)

	It("loads the address from .env", func() {
		writeDotenv(httpAddrEnv + "=" + dotenvAddr + "\n")

		cfg, err := config.Load()
		Expect(err).NotTo(HaveOccurred())
		Expect(cfg.HTTPAddr).To(Equal(dotenvAddr))
	})

	DescribeTable("resolves the process variable before .env",
		func(value, expected string) {
			writeDotenv(httpAddrEnv + "=" + dotenvAddr + "\n")
			GinkgoT().Setenv(httpAddrEnv, value)

			cfg, err := config.Load()
			Expect(err).NotTo(HaveOccurred())
			Expect(cfg.HTTPAddr).To(Equal(expected))
		},
		Entry("explicit override", "127.0.0.1:8082", "127.0.0.1:8082"),
		Entry("explicit reset", "", defaultAddr),
	)

	It("uses the default for an empty .env value", func() {
		writeDotenv(httpAddrEnv + "=\n")

		cfg, err := config.Load()
		Expect(err).NotTo(HaveOccurred())
		Expect(cfg.HTTPAddr).To(Equal(defaultAddr))
	})

	DescribeTable("accepts listen address formats",
		func(addr string) {
			GinkgoT().Setenv(httpAddrEnv, addr)

			cfg, err := config.Load()
			Expect(err).NotTo(HaveOccurred())
			Expect(cfg.HTTPAddr).To(Equal(addr))
		},
		Entry("wildcard bind", ":8080"),
		Entry("IPv6 loopback", "[::1]:8080"),
	)

	It("rejects a malformed address without echoing its value", func() {
		const invalid = "invalid-address-marker"
		GinkgoT().Setenv(httpAddrEnv, invalid)

		_, err := config.Load()
		Expect(err).To(MatchError(ContainSubstring(httpAddrEnv)))
		Expect(err).NotTo(MatchError(ContainSubstring(invalid)))
	})

	It("rejects malformed .env syntax without exposing its contents", func() {
		const sensitive = "private-test-marker"
		writeDotenv(httpAddrEnv + "=\"" + sensitive + "\n")

		_, err := config.Load()
		Expect(err).To(MatchError(ContainSubstring(".env")))
		Expect(err).NotTo(MatchError(ContainSubstring(sensitive)))
	})

	It("reports when .env cannot be read", func() {
		Expect(os.Mkdir(".env", 0o700)).To(Succeed())

		_, err := config.Load()
		Expect(err).To(MatchError(ContainSubstring(".env")))
	})

	It("loads an optional PostgreSQL URL from .env and allows environment overrides", func() {
		writeDotenv(databaseEnv + "=postgres://demo@127.0.0.1:55432/from_file?sslmode=disable\n")
		cfg, err := config.Load()
		Expect(err).NotTo(HaveOccurred())
		Expect(cfg.Database).NotTo(BeNil())
		Expect(cfg.Database.ConnConfig.Database).To(Equal("from_file"))

		GinkgoT().Setenv(databaseEnv, "postgresql://demo@127.0.0.1:55432/from_env?sslmode=disable")
		cfg, err = config.Load()
		Expect(err).NotTo(HaveOccurred())
		Expect(cfg.Database).NotTo(BeNil())
		Expect(cfg.Database.ConnConfig.Database).To(Equal("from_env"))
	})

	It("leaves the database unconfigured for an empty environment override", func() {
		writeDotenv(databaseEnv + "=postgres://demo@127.0.0.1:55432/pennyos?sslmode=disable\n")
		GinkgoT().Setenv(databaseEnv, "")
		cfg, err := config.Load()
		Expect(err).NotTo(HaveOccurred())
		Expect(cfg.Database).To(BeNil())
	})

	DescribeTable("rejects invalid PostgreSQL URLs without exposing credentials",
		func(value string) {
			GinkgoT().Setenv(databaseEnv, value)
			_, err := config.Load()
			Expect(err).To(MatchError(ContainSubstring(databaseEnv)))
			Expect(err).NotTo(MatchError(ContainSubstring("private-marker")))
		},
		Entry("wrong scheme", "https://demo:private-marker@localhost/pennyos"),
		Entry("missing host", "postgres://demo:private-marker@/pennyos"),
		Entry("missing database", "postgres://demo:private-marker@localhost/"),
		Entry("database cleared by a query parameter", "postgres://demo:private-marker@localhost/pennyos?dbname="),
		Entry("invalid port", "postgres://demo:private-marker@localhost:99999/pennyos"),
	)
})

func writeDotenv(contents string) {
	GinkgoHelper()
	Expect(os.WriteFile(".env", []byte(contents), 0o600)).To(Succeed())
}
