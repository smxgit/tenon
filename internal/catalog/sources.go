package catalog

// source says what an entry is; Generate reads the rest from the code.
type source struct {
	Name, Category string
	// Dir is the package directory from the repository root.
	Dir string
	// Subject is the declaration of Dir whose doc gives the summary and
	// description; "" means the package doc.
	Subject string
	Module  string
	Wiring  Wiring
	// Config lists the configuration structs, all in the root module.
	Config []configRef
	// Example is the name of an Example function in Dir's tests.
	Example string
	// Ignore, Note and Requires are copied to the Entry.
	Ignore, Note string
	Requires     []string
}

// configRef is a configuration struct bound under Prefix.
type configRef struct {
	Dir, Struct, Prefix string
}

const starters = "github.com/smxgit/tenon/starters/"

var dataConfig = []configRef{{".", "datasourceConfig", "datasource"}, {".", "dataConfig", "data"}}

func database(name string) source {
	return source{
		Name: name, Category: "database", Dir: "starters/" + name, Module: starters + name,
		Wiring:  Wiring{Kind: Database, Code: name + ".Driver()", Imports: []string{starters + name}, Detect: name + ".Driver"},
		Config:  dataConfig,
		Example: "ExampleDriver",
	}
}

var sources = []source{
	database("sqlite"),
	database("pg"),
	database("mysql"),
	{
		Name: "argon2", Category: "security", Dir: "starters/argon2", Module: starters + "argon2",
		Wiring: Wiring{Kind: Snippet, Code: "security.Hashers(argon2.New(), security.PBKDF2{})",
			Imports: []string{starters + "argon2", "github.com/smxgit/tenon/security"}, Detect: "argon2.New"},
		Example: "ExampleNew",
	},
	{
		Name: "auth", Category: "security", Dir: "security", Subject: "NewAuth",
		Wiring: Wiring{Kind: Snippet, Code: "auth := security.NewAuth(security.AuthOptions{Accounts: users})",
			Imports: []string{"github.com/smxgit/tenon/security"}, Detect: "security.NewAuth"},
		Example: "ExampleNewAuth",
	},
	{
		Name: "sql-sessions", Category: "security", Dir: "security", Subject: "NewSQLStore",
		Wiring: Wiring{Kind: Snippet, Code: "a.SessionStore(security.NewSQLStore(db))",
			Imports: []string{"github.com/smxgit/tenon/security"}, Detect: "security.NewSQLStore"},
		Example: "ExampleNewSQLStore",
	},
	{
		Name: "totp", Category: "security", Dir: "security", Subject: "TOTP",
		Wiring: Wiring{Kind: Snippet, Code: "totp := security.TOTP{Secret: secret}",
			Imports: []string{"github.com/smxgit/tenon/security"}, Detect: "security.NewTOTPSecret"},
		Example: "ExampleTOTP",
	},
	{
		Name: "passkeys", Category: "security", Dir: "security", Subject: "NewPasskeys",
		Wiring: Wiring{Kind: Snippet, Code: `passkeys, err := security.NewPasskeys(security.PasskeyOptions{RPID: "example.com"})`,
			Imports: []string{"github.com/smxgit/tenon/security"}, Detect: "security.NewPasskeys"},
		Example: "ExampleNewPasskeys",
	},
	{
		Name: "cache", Category: "data", Dir: "cache",
		Wiring: Wiring{Kind: Snippet, Code: "products := cache.New[int, Product](cache.Options{TTL: time.Minute, MaxEntries: 10000})",
			Imports: []string{"github.com/smxgit/tenon/cache", "time"}, Detect: "cache.New"},
		Example: "ExampleNew",
	},
	{Name: "security", Category: "security", Dir: ".", Subject: "securityConfig", Config: []configRef{{".", "securityConfig", "security"}}},
	{Name: "server", Category: "web", Dir: "server", Config: []configRef{{"server", "Config", "server"}, {".", "shutdownConfig", "server.shutdown"}}},
	{Name: "site", Category: "web", Dir: ".", Subject: "siteConfig", Config: []configRef{{".", "siteConfig", "web"}, {".", "webConfig", "server"}, {"web", "CompressionConfig", "server.compression"}}},
	{
		Name: "acme", Category: "web", Dir: "server", Subject: "ACMEConfig", Wiring: Wiring{Kind: ConfigOnly},
		Config: []configRef{{"server", "ACMEConfig", "server.tls.acme"}},
	},
	{
		Name: "mail", Category: "messaging", Dir: "mail",
		Wiring: Wiring{Kind: Install, Code: "mail.Module(mailFiles)", Imports: []string{"github.com/smxgit/tenon/mail"},
			Embed: "mail", Var: "mailFiles", Detect: "mail.Module"},
		Config:  []configRef{{"mail", "mailConfig", "mail"}},
		Example: "ExampleMailer_Send",
	},
	{
		Name: "jobs", Category: "ops", Dir: "jobs",
		Wiring: Wiring{Kind: Install, Code: "jobs.Module(db)", Imports: []string{"github.com/smxgit/tenon/jobs"},
			Detect: "jobs.Module", After: "Database"},
		Config:  []configRef{{"jobs", "Config", "jobs"}},
		Example: "ExampleDefine",
	},
	{
		Name: "files", Category: "web", Dir: "files",
		Wiring:  Wiring{Kind: Install, Code: "files.Module()", Imports: []string{"github.com/smxgit/tenon/files"}, Detect: "files.Module"},
		Config:  []configRef{{"files", "Config", "files"}},
		Example: "ExampleStore_Save",
		Ignore:  "/data/files/",
		Note:    "In a container, mount a volume on files.dir (data/files by default): the files written there are lost with the container otherwise",
	},
	{
		Name: "sse", Category: "web", Dir: "sse",
		Wiring:  Wiring{Kind: Install, Code: "sse.Module()", Imports: []string{"github.com/smxgit/tenon/sse"}, Detect: "sse.Module"},
		Config:  []configRef{{"sse", "Config", "sse"}},
		Example: "ExampleHub_Publish",
	},
	{
		Name: "sse-relay", Category: "web", Dir: "sse", Subject: "Relay",
		Wiring: Wiring{Kind: Install, Code: "sse.Relay(db)", Imports: []string{"github.com/smxgit/tenon/sse"},
			Detect: "sse.Relay", After: "Database"},
		Config:   []configRef{{"sse", "RelayConfig", "sse"}},
		Example:  "ExampleRelay",
		Requires: []string{"sse"},
	},
	{Name: "log", Category: "ops", Dir: "observe", Subject: "LogConfig", Config: []configRef{{"observe", "LogConfig", "log"}}},
	{Name: "management", Category: "ops", Dir: "server", Subject: "ManagementConfig", Config: []configRef{{"server", "ManagementConfig", "management"}}},
	{
		Name: "openapi", Category: "ops", Dir: ".", Subject: "openAPIConfig", Wiring: Wiring{Kind: ConfigOnly},
		Config: []configRef{{".", "openAPIConfig", "management.openapi"}},
	},
}
