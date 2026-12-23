# Installs the latest aviator release into ~\.local\bin, puts it on PATH, and checks that new terminals
# (including the ones coding agents start) find it. Run it again to upgrade.
# $env:AVIATOR_RELEASE_CHANNEL = 'nightly' installs the newest nightly instead.

function Install-Aviator {
	$ErrorActionPreference = 'Stop'
	$ProgressPreference = 'SilentlyContinue'
	[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

	$repo = 'https://github.com/aviator-co/aviator-cli'
	$dir = Join-Path $HOME '.local\bin'
	$arch = switch ($env:PROCESSOR_ARCHITECTURE) {
		'AMD64' { 'x86_64' }
		'ARM64' { 'arm64' }
		default { throw "aviator: unsupported architecture $env:PROCESSOR_ARCHITECTURE" }
	}

	# Windows PowerShell started by a program run from PowerShell 7 looks up PowerShell 7's modules and can't load them.
	Import-Module "$PSHOME\Modules\Microsoft.PowerShell.Utility", "$PSHOME\Modules\Microsoft.PowerShell.Archive"

	$latest = switch ($env:AVIATOR_RELEASE_CHANNEL) {
		{ $_ -in $null, '', 'stable' } { "$repo/releases/latest/download" }
		'nightly' {
			if ((Invoke-WebRequest -UseBasicParsing "$repo/releases.atom").Content -notmatch '/releases/tag/([^"]+-nightly)"') {
				throw "aviator: couldn't find the newest nightly on GitHub"
			}
			"$repo/releases/download/$($Matches[1])"
		}
		default { throw 'aviator: AVIATOR_RELEASE_CHANNEL must be stable or nightly' }
	}
	$tmp = Join-Path ([IO.Path]::GetTempPath()) ([Guid]::NewGuid())
	New-Item -ItemType Directory $tmp | Out-Null
	try {
		Invoke-WebRequest -UseBasicParsing "$latest/checksums.txt" -OutFile "$tmp\checksums.txt"
		$expected, $archive = (Get-Content "$tmp\checksums.txt" | Where-Object { $_ -like "*_windows_$arch.zip" }) -split '\s+'
		if (-not $archive) {
			throw "aviator: the release has no Windows $arch build"
		}
		$tag = $archive -replace '^aviator-cli_(.+)_windows_.*$', 'v$1'
		Invoke-WebRequest -UseBasicParsing "$latest/$archive" -OutFile "$tmp\$archive"
		if ((Get-FileHash -Algorithm SHA256 "$tmp\$archive").Hash -ne $expected) {
			throw "aviator: checksum mismatch for $archive"
		}

		Expand-Archive "$tmp\$archive" -DestinationPath $tmp
		New-Item -ItemType Directory -Force $dir | Out-Null
		$exe = Join-Path $dir 'aviator.exe'
		Remove-Item "$exe.old" -Force -ErrorAction SilentlyContinue
		$upgrade = Test-Path $exe
		if ($upgrade) {
			Move-Item $exe "$exe.old" -Force
		}
		Move-Item "$tmp\aviator.exe" $exe
	} finally {
		Remove-Item $tmp -Recurse -Force
	}
	Write-Host "Installed aviator $tag to $exe"
	if (-not $upgrade) {
		Write-Host 'Next, run `aviator init` to set up your coding agents and sign in.'
	}

	$userPath = (Get-Item 'HKCU:\Environment').GetValue('Path', '', 'DoNotExpandEnvironmentNames')
	if (($userPath -split ';') -notcontains $dir) {
		$userPath = "$dir;$userPath".TrimEnd(';')
		New-ItemProperty -Path 'HKCU:\Environment' -Name Path -PropertyType ExpandString -Value $userPath -Force | Out-Null
		# A registry write alone doesn't tell Explorer that PATH changed; setting a variable through .NET does.
		[Environment]::SetEnvironmentVariable('AVIATOR_INSTALLER', '1', 'User')
		[Environment]::SetEnvironmentVariable('AVIATOR_INSTALLER', $null, 'User')
		Write-Host "Added $dir to your PATH."
		Write-Host 'Restart any running Claude Code, Codex or Cursor sessions so they pick up the new PATH.'
	}
	if (($env:Path -split ';') -notcontains $dir) {
		$env:Path = "$dir;$env:Path"
	}

	$newTerminalPath = [Environment]::GetEnvironmentVariable('Path', 'Machine') + ';' + $userPath
	$found = $newTerminalPath -split ';' | Where-Object { $_ } |
		ForEach-Object { Join-Path ([Environment]::ExpandEnvironmentVariables($_)) 'aviator.exe' } |
		Where-Object { Test-Path $_ } | Select-Object -First 1
	if ($found -ne $exe) {
		throw "aviator: new terminals won't run $exe, so coding agents won't either: aviator is $(if ($found) { $found } else { 'nothing' }). Put $dir first on your PATH, then open a new terminal."
	}
	Write-Host "New terminals, including the ones Claude Code, Codex and Cursor start, find aviator at $exe."
}

Install-Aviator
