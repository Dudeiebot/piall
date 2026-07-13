CREATE TABLE integrated_apis (
  id VARCHAR NOT NULL PRIMARY KEY,
  name VARCHAR NOT NULL,
  url TEXT NOT NULL,
  status VARCHAR(50) DEFAULT 'unknown',
  last_check_at TIMESTAMP,
  response_time INTEGER,
  created_at TIMESTAMP NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMP NOT NULL DEFAULT NOW(),
  deleted_at TIMESTAMP
);

CREATE TABLE health_checks (
  id VARCHAR NOT NULL PRIMARY KEY,
  api_id VARCHAR REFERENCES integrated_apis(id) ON DELETE CASCADE,
  status VARCHAR NOT NULL,
  response_time INTEGER,
  checked_at TIMESTAMP,
  error_message TEXT,
  created_at TIMESTAMP NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMP NOT NULL DEFAULT NOW(),
  deleted_at TIMESTAMP
);

CREATE TABLE incidents (
  id VARCHAR NOT NULL PRIMARY KEY,
  api_id VARCHAR REFERENCES integrated_apis(id) ON DELETE CASCADE,
  created_at TIMESTAMP,
  resolved_at TIMESTAMP,
  duration INTEGER,
  updated_at TIMESTAMP NOT NULL DEFAULT NOW(),
  deleted_at TIMESTAMP
);
