package sshproxy_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net"
	"testing"

	"github.com/hymn-dev/hymn/apps/server/internal/crypto"
	"github.com/hymn-dev/hymn/apps/server/internal/secretproxy/sshproxy"
	"golang.org/x/crypto/ssh"
)

func TestValidateCommandReadOnlyAllowlist(t *testing.T) {
	t.Parallel()

	allowed := []string{
		"ls -la /var/log",
		"cat /etc/os-release",
		"head -n 20 /var/log/app.log",
		"tail -n 50 /var/log/app.log",
		"grep -i error /var/log/app.log",
		"ps aux",
		"df -h",
		"free -m",
		"ss -tulpn",
		"systemctl status nginx",
		"docker ps -a",
		"uptime",
		"whoami",
	}

	for _, cmd := range allowed {
		verdict, err := sshproxy.ValidateCommand(cmd, false)
		if err != nil {
			t.Fatalf("ValidateCommand(%q) error = %v", cmd, err)
		}
		if verdict.ActionClass != "read" {
			t.Fatalf("ValidateCommand(%q).ActionClass = %q, want read", cmd, verdict.ActionClass)
		}
	}
}

func TestValidateCommandRejectsMetacharactersAndChaining(t *testing.T) {
	t.Parallel()

	blocked := []string{
		"ls; id",
		"ls && whoami",
		"ls || whoami",
		"ps aux | grep node",
		"echo `id`",
		"echo $(whoami)",
		"cat /etc/hosts > /tmp/x",
		"cat /etc/hosts >> /tmp/x",
		"cat < /etc/passwd",
		"ls\nid",
		"ls\rid",
		"ls &",
		"echo ${HOME}",
		`ls $\(id)`,
		`ls "$\(cat /etc/shadow)"`,
		`ls $HOME`,
		`cat '$SECRET'`,
		`ls \; id`,
		`cat /etc/hosts \> /tmp/x`,
		`ls \`,
	}

	for _, cmd := range blocked {
		_, err := sshproxy.ValidateCommand(cmd, true)
		if !errors.Is(err, sshproxy.ErrPolicyBlocked) {
			t.Fatalf("ValidateCommand(%q) err = %v, want ErrPolicyBlocked", cmd, err)
		}
	}
}

func TestValidateCommandShellQuotesArgs(t *testing.T) {
	t.Parallel()

	verdict, err := sshproxy.ValidateCommand(`grep -i "error line" /var/log/app.log`, false)
	if err != nil {
		t.Fatalf("ValidateCommand err = %v", err)
	}
	wantShell := `'grep' '-i' 'error line' '/var/log/app.log'`
	if verdict.ShellCommand != wantShell {
		t.Fatalf("ShellCommand = %q, want %q", verdict.ShellCommand, wantShell)
	}
	if got := sshproxy.ShellQuoteArgs([]string{"grep", "it's", "/var/log/*.log"}); got != `'grep' 'it'\''s' '/var/log/*.log'` {
		t.Fatalf("ShellQuoteArgs() = %q", got)
	}
}

func TestValidateCommandHardBlocksDestructiveAndClassifiesWrite(t *testing.T) {
	t.Parallel()

	universalBlocked := []string{
		"rm -rf /",
		"rm -fr /*",
		"rm --no-preserve-root -rf /tmp",
		"mkfs.ext4 /dev/sda1",
		"dd if=/dev/zero of=/dev/sda",
		"chmod 777 /",
		"cat /root/.ssh/authorized_keys",
	}
	for _, cmd := range universalBlocked {
		for _, isOwner := range []bool{false, true} {
			_, err := sshproxy.ValidateCommand(cmd, isOwner)
			if !errors.Is(err, sshproxy.ErrPolicyBlocked) {
				t.Fatalf("ValidateCommand(%q, isOwner=%v) err = %v, want ErrPolicyBlocked", cmd, isOwner, err)
			}
		}
	}

	nonOwnerBlocked := []string{
		"dd if=/dev/zero of=/tmp/zero.img",
		"shutdown -h now",
		"reboot",
		"chmod 777 /var/www",
	}
	for _, cmd := range nonOwnerBlocked {
		_, err := sshproxy.ValidateCommand(cmd, false)
		if !errors.Is(err, sshproxy.ErrPolicyBlocked) {
			t.Fatalf("ValidateCommand(%q, isOwner=false) err = %v, want ErrPolicyBlocked", cmd, err)
		}
	}

	// Non-destructive write commands classify as ActionClass="write" (gated by ACL ActionWrite).
	writeCmds := []string{
		"systemctl restart nginx",
		"docker restart web",
		"touch /tmp/deploy-marker",
	}
	for _, cmd := range writeCmds {
		verdict, err := sshproxy.ValidateCommand(cmd, false)
		if err != nil {
			t.Fatalf("ValidateCommand(%q) err = %v", cmd, err)
		}
		if verdict.ActionClass != "write" {
			t.Fatalf("ValidateCommand(%q).ActionClass = %q, want write", cmd, verdict.ActionClass)
		}
	}
}

func TestValidateCommandBlocksWrappersAndShellBypass(t *testing.T) {
	t.Parallel()

	wrapperBypass := []string{
		"sudo rm -rf /",
		"sudo -u root rm -rf /",
		"sudo -- rm -rf /",
		"doas mkfs.ext4 /dev/sda1",
		"env FOO=bar dd if=/dev/zero of=/dev/sda",
		"sudo env -i rm -rf /etc",
		"nohup dd if=/dev/zero of=/dev/sda",
		`bash -c "rm -rf /"`,
		`sh -c "uptime"`,
		`zsh -c "id"`,
		`dash -c "id"`,
		`sudo bash -c "rm -rf /"`,
		"xargs rm -rf /",
		`su -c "uptime"`,
		"sudo",
	}
	for _, cmd := range wrapperBypass {
		for _, isOwner := range []bool{false, true} {
			if _, err := sshproxy.ValidateCommand(cmd, isOwner); !errors.Is(err, sshproxy.ErrPolicyBlocked) {
				t.Fatalf("ValidateCommand(%q, isOwner=%v) err = %v, want ErrPolicyBlocked", cmd, isOwner, err)
			}
		}
	}

	// Non-owner also blocked from wrapped non-owner-destructive commands.
	if _, err := sshproxy.ValidateCommand("nohup shutdown -h now", false); !errors.Is(err, sshproxy.ErrPolicyBlocked) {
		t.Fatalf("ValidateCommand(nohup shutdown, isOwner=false) err = %v, want ErrPolicyBlocked", err)
	}
}

func TestMatchesAllowedCommands(t *testing.T) {
	t.Parallel()

	allowed := []string{"uptime", "systemctl status *"}
	v1, _ := sshproxy.ValidateCommand("uptime", false)
	v2, _ := sshproxy.ValidateCommand("systemctl status nginx", false)
	v3, _ := sshproxy.ValidateCommand("whoami", false)
	v4, _ := sshproxy.ValidateCommand("systemctl restart nginx", false)

	if !sshproxy.MatchesAllowedCommands(v1.Tokens, allowed) {
		t.Fatalf("expected uptime to match allowedCommands")
	}
	if !sshproxy.MatchesAllowedCommands(v2.Tokens, allowed) {
		t.Fatalf("expected systemctl status nginx to match allowedCommands")
	}
	if sshproxy.MatchesAllowedCommands(v3.Tokens, allowed) {
		t.Fatalf("expected whoami to be rejected by allowedCommands")
	}
	if sshproxy.MatchesAllowedCommands(v4.Tokens, allowed) {
		t.Fatalf("expected systemctl restart nginx to be rejected by allowedCommands")
	}

	strictCat := []string{"cat /var/log/app.log"}
	vCatOK, _ := sshproxy.ValidateCommand("cat /var/log/app.log", false)
	vCatExtra, _ := sshproxy.ValidateCommand("cat /var/log/app.log /etc/shadow", false)
	if !sshproxy.MatchesAllowedCommands(vCatOK.Tokens, strictCat) {
		t.Fatalf("expected exact cat /var/log/app.log to match non-wildcard allowedCommands")
	}
	if sshproxy.MatchesAllowedCommands(vCatExtra.Tokens, strictCat) {
		t.Fatalf("expected cat /var/log/app.log /etc/shadow with trailing arg to be rejected by non-wildcard allowedCommands")
	}
}

func TestVerifyHostKeyFingerprintFailClosed(t *testing.T) {
	t.Parallel()

	pub1, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey err = %v", err)
	}
	sshPub1, err := ssh.NewPublicKey(pub1)
	if err != nil {
		t.Fatalf("NewPublicKey err = %v", err)
	}
	fp1 := ssh.FingerprintSHA256(sshPub1)

	pub2, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("GenerateKey 2 err = %v", err)
	}
	sshPub2, err := ssh.NewPublicKey(pub2)
	if err != nil {
		t.Fatalf("NewPublicKey 2 err = %v", err)
	}

	addr := &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 22}

	if err := sshproxy.VerifyHostKeyFingerprint("")("127.0.0.1:22", addr, sshPub1); !errors.Is(err, sshproxy.ErrSourceUnavailable) {
		t.Fatalf("empty fingerprint err = %v, want ErrSourceUnavailable", err)
	}
	if err := sshproxy.VerifyHostKeyFingerprint(fp1)("127.0.0.1:22", addr, sshPub2); !errors.Is(err, sshproxy.ErrSourceUnavailable) {
		t.Fatalf("mismatched fingerprint err = %v, want ErrSourceUnavailable", err)
	}
	if err := sshproxy.VerifyHostKeyFingerprint(fp1)("127.0.0.1:22", addr, sshPub1); err != nil {
		t.Fatalf("matching fingerprint err = %v, want nil", err)
	}

	// Executor fails closed when host_key_fingerprint is missing.
	sealer, _ := crypto.NewAESGCMSealer("MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=")
	sealed, _ := sealer.Seal("ssh-password")
	exec := sshproxy.NewGolangSSHExecutor(sealer)
	_, err = exec.Exec(context.Background(), sshproxy.ExecRequest{
		Host:            "127.0.0.1",
		Port:            22,
		Username:        "deploy",
		EncryptedSecret: sealed,
		Command:         "uptime",
	})
	if !errors.Is(err, sshproxy.ErrSourceUnavailable) {
		t.Fatalf("Exec without fingerprint err = %v, want ErrSourceUnavailable", err)
	}
}
