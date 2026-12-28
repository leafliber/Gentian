-- The entire configuration, including the SMTP login, is sealed with the site key.
CREATE TABLE smtp_settings (
 id INTEGER PRIMARY KEY CHECK (id = 1),
 secret TEXT NOT NULL
);
