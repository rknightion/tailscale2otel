package devices

// Test-only access to private state lets the export checks look for the
// actual random key and digests without making randomness configurable.
func (c *Collector) AddressKeyForTest() [32]byte              { return c.addresses.key }
func (c *Collector) AddressDigestsForTest() addressDigests    { return c.addresses.previous }
func (c *Collector) PostureSignatureForTest(id string) string { return c.lastPosture[id] }
