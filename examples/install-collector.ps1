# Copyright (c) 2026 Smart PSA GmbH
# SPDX-License-Identifier: MIT

#Requires -Version 5.1
#Requires -RunAsAdministrator

[CmdletBinding(SupportsShouldProcess)]
param(
    [Parameter(Mandatory)]
    [ValidatePattern('^(?:[a-zA-Z0-9.-]+|\[[0-9a-fA-F:]+\]):[0-9]{1,5}$')]
    [string] $Server,
    [ValidateSet('native', 'ipban', 'mqtt', 'docker', 'kubernetes', 'keycloak', 'json', 'nginx', 'apache')]
    [string[]] $Sources = @('native'),
    [Parameter(Mandatory)]
    [System.Management.Automation.PSCredential] $Credential
)

$ErrorActionPreference = 'Stop'
$name = 'SmartPSACollector'
$program = Join-Path $env:ProgramFiles 'SmartPSA\monitor.exe'
$identity = Join-Path $env:ProgramData 'SmartPSA\identity'
$state = Join-Path $env:ProgramData 'SmartPSA\state\group'
$port = [int] ($Server.Split(':')[-1])
if ($port -lt 1 -or $port -gt 65535) { throw 'Invalid server port' }
if (Get-Service -Name $name -ErrorAction SilentlyContinue) { throw 'Service already installed' }
if (-not (Test-Path -LiteralPath $program -PathType Leaf)) { throw "Missing $program" }
foreach ($file in 'ca.pem', 'cert.pem', 'key.pem') {
    $path = Join-Path $identity $file
    if (-not (Test-Path -LiteralPath $path -PathType Leaf)) { throw "Missing $path" }
}
if (-not (Test-Path -LiteralPath $state -PathType Container)) { throw "Prepare access rights on $state before installation" }
$selection = (($Sources | ForEach-Object { $_.ToLowerInvariant() } | Sort-Object -Unique) -join ',')
if (-not $selection) { throw 'Select at least one source' }
$command = '"{0}" collect -windows-service -identity "{1}" -server {2} -sources {3}' -f $program, $identity, $Server, $selection
if ($PSCmdlet.ShouldProcess($name, 'Register collector with automatic startup')) {
    if (-not [System.Diagnostics.EventLog]::SourceExists($name)) {
        New-EventLog -LogName Application -Source $name
    }
    New-Service -Name $name -DisplayName 'Smart PSA Collector' -BinaryPathName $command -Credential $Credential -StartupType Automatic
}
