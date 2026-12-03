package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/fatih/color"
)

// Password keeps login, password and other
// this should be called Entry.
type Password struct {
	Key         string
	Login       string
	Password    string
	Description string
}

func (p *Password) Print() {
	fmt.Printf("Key:         %s\n", p.Key)
	fmt.Printf("Login:       %s\n", p.Login)
	fmt.Printf("Password:    ")
	c := color.New(color.FgWhite).Add(color.BgWhite)
	c.Print(p.Password)
	fmt.Println()
	fmt.Printf("Description: %s\n", p.Description)
}

// Database holds entries and metainfo
type Database struct {
	FileName string
	Password string
	Entries  map[string]Password
}

// New crates a database instance. It doesn't open/create a file.
func New(fileName, password string) *Database {
	database = &Database{
		FileName: fileName,
		Password: password,
		Entries:  make(map[string]Password),
	}
	return database
}

// Load reads a file. Both the current (v2) format and the legacy
// OpenPGP format are accepted; Save always writes v2.
func (d *Database) Load() error {

	data, err := os.ReadFile(d.FileName)
	if os.IsNotExist(err) {
		return err
	}
	if err != nil {
		return fmt.Errorf("couldn't open db file %s: %s", d.FileName, err)
	}

	var plaintext []byte
	if isV2(data) {
		plaintext, err = decryptV2(data, d.Password)
	} else {
		plaintext, err = decryptLegacy(data, d.Password)
		if err == nil {
			fmt.Println("Database uses the legacy format; it will be upgraded on the next save.")
		}
	}
	if err != nil {
		return fmt.Errorf("decryption failed: %s", err)
	}

	fmt.Printf("Loading %s\n", d.FileName)
	err = json.Unmarshal(plaintext, &d.Entries)
	if err != nil {
		return fmt.Errorf("unmarshalling failed: %s", err)
	}

	fmt.Printf("Got %d passwords\n", len(d.Entries))
	return nil
}

// Save stores database into a file, always in the v2 format. It writes
// to a temporary file first and renames it, so a failed save never
// destroys the existing database.
func (d *Database) Save() error {

	blob, err := json.MarshalIndent(&d.Entries, "", "    ")
	if err != nil {
		return fmt.Errorf("marshalling failed: %s", err)
	}

	ciphertext, err := encryptV2(blob, d.Password)
	if err != nil {
		return fmt.Errorf("encryption failed: %s", err)
	}

	dir, base := filepath.Split(d.FileName)
	if dir == "" {
		dir = "."
	}
	tmp, err := os.CreateTemp(dir, "."+base+".tmp-*")
	if err != nil {
		return fmt.Errorf("creating temporary file for '%s' failed: %s", d.FileName, err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // no-op after a successful rename

	if _, err = tmp.Write(ciphertext); err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("writing %s failed: %s", d.FileName, err)
	}

	if err := os.Rename(tmpName, d.FileName); err != nil {
		return fmt.Errorf("replacing %s failed: %s", d.FileName, err)
	}

	fmt.Printf("Saved %s\n", d.FileName)
	return nil
}

// Add add entry to a database.
func (d *Database) Add(key, login, pass, description string) {

	var p Password
	p.Key = key
	p.Login = login
	p.Password = pass
	p.Description = description

	d.Entries[key] = p
}

// Delete deletes entry.
func (d *Database) Delete(key string) {
	delete(d.Entries, key)
}

// Get retrieves entry if any otherwise returns nil.
func (d *Database) Get(key string) *Password {
	p, exists := d.Entries[key]
	if exists {
		return &p
	}
	return nil
}

func searchMatch(pass Password, q string) bool {

	if q == "" {
		return true
	}

	return strings.Contains(pass.Key, q) || strings.Contains(pass.Login, q) ||
		strings.Contains(pass.Description, q)
}

type byName []Password

func (s byName) Len() int           { return len(s) }
func (s byName) Swap(i, j int)      { s[i], s[j] = s[j], s[i] }
func (s byName) Less(i, j int) bool { return s[i].Key < s[j].Key }

// Search returns entries matching query.
func (d *Database) Search(q string) []Password {
	var res = []Password{}

	for _, pass := range d.Entries {
		if searchMatch(pass, q) {
			res = append(res, pass)
		}
	}

	sort.Sort(byName(res))
	return res
}

func (d *Database) CSV() string {

	var buf bytes.Buffer
	fmt.Fprintf(&buf, "name;login;password;notes\n")

	for _, entry := range d.Entries {
		fmt.Fprintf(&buf, "%s;%s;%s;%s\n",
			entry.Key,
			entry.Login,
			entry.Password,
			entry.Description)
	}

	return buf.String()
}
