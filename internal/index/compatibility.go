package index

// sessionVersionColumn supports passive reads of an old index without
// migrating it. Writable opens add the column; read-only cache warmup does not.
func (d *DB) sessionVersionColumn() (string, error) {
	rows, err := d.sql.Query(`PRAGMA table_info(sessions)`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notNull, pk int
		var name, kind string
		var value any
		if err := rows.Scan(&cid, &name, &kind, &notNull, &value, &pk); err != nil {
			return "", err
		}
		if name == "agent_version" {
			return `COALESCE(agent_version,'')`, nil
		}
	}
	return `''`, rows.Err()
}

func (d *DB) sessionKeyColumn() (string, error) {
	rows, err := d.sql.Query(`PRAGMA table_info(sessions)`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var cid, notNull, pk int
		var name, kind string
		var value any
		if err := rows.Scan(&cid, &name, &kind, &notNull, &value, &pk); err != nil {
			return "", err
		}
		if name == "session_key" {
			return `COALESCE(session_key,'')`, nil
		}
	}
	return `''`, rows.Err()
}
