package inventory

// ToolsetChange compares tools to the hash recorded at first sighting.
// An empty baselineHash means this is the first sighting, which is not a
// change. changed is true only when a later observation hashes differently.
// That difference is the rug-pull signal: a known server's tool names,
// descriptions, or input schemas no longer match the first sighting.
func ToolsetChange(baselineHash string, tools []Tool) (currentHash string, changed bool, err error) {
	currentHash, err = HashTools(tools)
	if err != nil {
		return "", false, err
	}
	if baselineHash == "" {
		return currentHash, false, nil
	}
	return currentHash, currentHash != baselineHash, nil
}
