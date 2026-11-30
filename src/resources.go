// Package resources embeds the existing PHP tools in the Go executable.
package resources

import "embed"

//go:embed Assets/DatabaseTools/common.php Assets/DatabaseTools/index.php Assets/DatabaseTools/install-prefill.php Assets/DatabaseTools/adminer.php Assets/DatabaseTools/root-config-sync.php Assets/DatabaseTools/cms-admin-reset.php Assets/DatabaseTools/previous-hashes.json db-manager/bootstrap.php db-manager/lang.php db-manager/action.php db-manager/style.css go-assets/db-config-parser.php Assets/app.ico
//go:embed go-assets/project-backup.php Assets/DatabaseTools/database-transfer.php
var Files embed.FS
