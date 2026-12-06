-- Accounts and their passkeys. Binary values (TOTP secrets, passkey
-- credentials) are stored as base64url text: the same column type works
-- on every database.
CREATE TABLE users (
	id VARCHAR(36) NOT NULL PRIMARY KEY,
	email VARCHAR(254) NOT NULL,
	password_hash VARCHAR(255) NOT NULL,
	totp_secret VARCHAR(100),
	totp_step BIGINT NOT NULL DEFAULT 0,
	handle VARCHAR(100) NOT NULL
);
CREATE UNIQUE INDEX users_email ON users (email);

-- Credential IDs reach 1023 bytes: the key is their SHA-256.
CREATE TABLE passkeys (
	id_hash CHAR(64) NOT NULL PRIMARY KEY,
	id TEXT NOT NULL,
	user_id VARCHAR(36) NOT NULL,
	public_key TEXT NOT NULL,
	sign_count BIGINT NOT NULL,
	transports VARCHAR(255) NOT NULL,
	backup_eligible BOOLEAN NOT NULL,
	backed_up BOOLEAN NOT NULL,
	FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
);
CREATE INDEX passkeys_user ON passkeys (user_id);
