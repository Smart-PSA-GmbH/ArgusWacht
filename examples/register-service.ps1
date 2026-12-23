# Copyright (c) 2026 Smart PSA GmbH
# SPDX-License-Identifier: MIT

#Requires -Version 5.1
#Requires -RunAsAdministrator

[CmdletBinding(SupportsShouldProcess, DefaultParameterSetName = 'New')]
param(
    [Parameter(ParameterSetName = 'New')]
    [switch] $NewAccount,
    [Parameter(ParameterSetName = 'Existing')]
    [switch] $ExistingAccount,
    [Parameter(ParameterSetName = 'Credential')]
    [ValidateNotNull()]
    [System.Management.Automation.PSCredential] $Credential
)

$ErrorActionPreference = 'Stop'
if (-not ($NewAccount -or $ExistingAccount -or $Credential)) {
    throw 'Bitte -NewAccount, -ExistingAccount oder -Credential angeben'
}
$program = Join-Path $PSScriptRoot 'monitor.exe'
$config = Join-Path $PSScriptRoot 'installation.json'
foreach ($file in $program, $config) {
    if (-not (Test-Path -LiteralPath $file -PathType Leaf)) { throw "Datei fehlt: $file" }
}
foreach ($directory in 'private', 'state') {
    $path = Join-Path $PSScriptRoot $directory
    if (-not (Test-Path -LiteralPath $path -PathType Container)) { throw "Verzeichnis fehlt: $path" }
}

$installation = Get-Content -LiteralPath $config -Encoding UTF8 -Raw | ConvertFrom-Json
if ($installation.role -isnot [string]) { throw 'Rolle in installation.json fehlt' }
switch -CaseSensitive ($installation.role) {
    'client' {
        $name = 'SmartPSACollector'
        $display = 'Smart PSA Collector'
    }
    'server' {
        $name = 'SmartPSAServer'
        $display = 'Smart PSA Server'
    }
    default { throw 'Rolle in installation.json muss client oder server sein' }
}
if (Get-Service -Name $name -ErrorAction SilentlyContinue) { throw "Dienst bereits installiert: $name" }
$command = '"{0}" start -windows-service' -f $program
$user = if ($NewAccount) { "NT SERVICE\$name" } elseif ($ExistingAccount) { 'vorhandenes Konto' } else { $Credential.UserName }
$action = "Dienst fuer $user registrieren, Lesen und Ausfuehren im Programmordner und Aendern in state erlauben"
$sources = @()
if ($NewAccount -and $installation.role -ceq 'client') {
    # Keep these fixed paths in sync with LocalServicePath and RemoteLogPath.
    $exports = @{
        docker     = 'C:\ProgramData\SmartPSA\docker.jsonl'
        kubernetes = 'C:\ProgramData\SmartPSA\kubernetes.jsonl'
        keycloak   = 'C:\ProgramData\SmartPSA\keycloak.jsonl'
        json       = 'C:\ProgramData\SmartPSA\applications.jsonl'
        mqtt       = 'C:\ProgramData\SmartPSA\mosquitto.log'
        ipban      = 'C:\IPBan\logfile.txt'
        nginx      = @('C:\ProgramData\SmartPSA\nginx\access.log', 'C:\ProgramData\SmartPSA\nginx\error.log')
        apache     = @('C:\ProgramData\SmartPSA\apache\access.log', 'C:\ProgramData\SmartPSA\apache\error.log')
    }
    if ($installation.sources -isnot [string]) { throw 'Quellen in installation.json fehlen' }
    foreach ($source in $installation.sources.Split(',')) {
        if ($source -cin $sources) { throw 'Doppelte Quelle in installation.json' }
        if ($source -ceq 'native') {
            $action += ', lokal zu Event Log Readers hinzufuegen (ausser auf Domaenencontrollern)'
        } elseif ($source -cin $exports.Keys) {
            $action += ", Lesen fuer $($exports[$source]) erlauben"
        } else {
            throw 'Unbekannte Windows-Quelle in installation.json'
        }
        $sources += $source
    }
}
if (-not $PSCmdlet.ShouldProcess($name, $action)) {
    return
}

if ($NewAccount) {
    # Resolve the virtual account SID before registering the service.
    $sc = Join-Path ([System.Environment]::SystemDirectory) 'sc.exe'
    $result = & $sc showsid $name
    $match = [regex]::Match(($result -join ' '), '\bS-1-5-80(?:-[0-9]+){5}\b')
    if ($LASTEXITCODE -ne 0 -or -not $match.Success) { throw "Dienst-SID nicht ermittelbar: $name" }
    $sid = [System.Security.Principal.SecurityIdentifier]::new($match.Value)
} else {
    $login = $Credential
    if ($ExistingAccount) {
        $login = Get-Credential -Message 'Dienstkonto als DOMAENE\Benutzer oder .\Benutzer eingeben'
    }
    if (-not $login -or [string]::IsNullOrWhiteSpace($login.UserName)) { throw 'Kein Dienstkonto angegeben' }
    $user = $login.UserName
    if ($user.StartsWith('.\')) { $user = [System.Environment]::MachineName + $user.Substring(1) }
    $sid = [System.Security.Principal.NTAccount]::new($user).Translate([System.Security.Principal.SecurityIdentifier])
}

function Grant-SmartPSAServiceAccess([string] $Path, [System.Security.AccessControl.FileSystemRights] $Rights) {
    $inherit = [System.Security.AccessControl.InheritanceFlags]'ContainerInherit, ObjectInherit'
    $access = Get-Acl -LiteralPath $Path
    $access.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new(
        $sid, $Rights, $inherit, 'None', 'Allow'))
    Set-Acl -LiteralPath $Path -AclObject $access -Confirm:$false
}

# Set required installation ACLs before registering. Optional source rights follow.
$state = Join-Path $PSScriptRoot 'state'
$oldRoot = Get-Acl -LiteralPath $PSScriptRoot
$oldState = Get-Acl -LiteralPath $state
try {
    Grant-SmartPSAServiceAccess -Path $PSScriptRoot -Rights ReadAndExecute
    Grant-SmartPSAServiceAccess -Path $state -Rights Modify
    if (-not [System.Diagnostics.EventLog]::SourceExists($name)) {
        New-EventLog -LogName Application -Source $name
    }
    if ($NewAccount) {
        # A virtual account requires a NULL password. Omit StartPassword.
        $service = Invoke-CimMethod -ClassName Win32_Service -MethodName Create -Confirm:$false -Arguments @{
            Name = $name
            DisplayName = $display
            PathName = $command
            ServiceType = [byte]16
            ErrorControl = [byte]1
            StartMode = 'Automatic'
            DesktopInteract = $false
            StartName = $user
        }
        if ($service.ReturnValue -ne 0) { throw "Win32_Service.Create fehlgeschlagen: $($service.ReturnValue)" }
    } else {
        New-Service -Name $name -DisplayName $display -BinaryPathName $command -Credential $login -StartupType Automatic -Confirm:$false
    }
} catch {
    try { Set-Acl -LiteralPath $PSScriptRoot -AclObject $oldRoot -Confirm:$false }
    catch { Write-Warning "Rechte im Programmordner pruefen: $_" }
    try { Set-Acl -LiteralPath $state -AclObject $oldState -Confirm:$false }
    catch { Write-Warning "Rechte in state pruefen: $_" }
    throw
}
function Grant-SmartPSAEventLogAccess {
    $role = (Get-CimInstance -ClassName Win32_ComputerSystem -Property DomainRole).DomainRole
    if ($role -in 4, 5) { throw 'Auf Domaenencontrollern die Leserechte manuell vergeben. Keine Gruppe geaendert.' }
    if ($null -eq $role -or $role -notin 0, 1, 2, 3) { throw 'Computerrolle unklar. Keine Gruppe geaendert.' }
    $readers = [System.Security.Principal.SecurityIdentifier]::new('S-1-5-32-573')
    $members = Get-LocalGroupMember -SID $readers
    if ($sid -notin $members.SID) {
        Add-LocalGroupMember -SID $readers -Member $user -Confirm:$false
    }
    Write-Output "Lokale Gruppe Event Log Readers fuer $user eingerichtet."
}

function Grant-SmartPSAExportRead([string] $Path) {
    # Reject junctions in the directory chain as well as redirected files.
    $parent = [System.IO.Directory]::GetParent($Path)
    while ($null -ne $parent) {
        if ($parent.Attributes -band [System.IO.FileAttributes]::ReparsePoint) {
            throw 'Verzeichnis fehlt oder ist ein Reparse Point.'
        }
        $parent = $parent.Parent
    }
    $item = Get-Item -LiteralPath $Path -Force
    if ($item -isnot [System.IO.FileInfo] -or $item.LinkType -or
        ($item.Attributes -band [System.IO.FileAttributes]'ReparsePoint, Device, Directory')) {
        throw 'Regulaere Datei ohne Verknuepfung erforderlich.'
    }
    # Apply the rule to the open file only, with no inheritance on its directory.
    $rights = [System.Security.AccessControl.FileSystemRights]'Read, ChangePermissions'
    $stream = [System.IO.FileStream]::new($Path, 'Open', $rights, 'ReadWrite', 4096, 'None')
    try {
        $acl = $stream.GetAccessControl()
        $acl.AddAccessRule([System.Security.AccessControl.FileSystemAccessRule]::new($sid, 'Read', 'Allow'))
        $stream.SetAccessControl($acl)
    } finally {
        $stream.Dispose()
    }
    Write-Output "Leserecht fuer $user eingerichtet auf $Path"
}

$pending = @()
foreach ($source in $sources) {
    try {
        if ($source -ceq 'native') {
            Grant-SmartPSAEventLogAccess
        } else {
            foreach ($path in $exports[$source]) {
                Grant-SmartPSAExportRead -Path $path
            }
        }
    } catch {
        $pending += $source
        if ($source -ceq 'native') {
            Write-Warning "Windows-Ereignisprotokolle fuer $user manuell freigeben. $_"
        } else {
            Write-Warning "Quelle $source erfordert den Export $($exports[$source]) und Leserechte fuer $user. $_"
        }
    }
}
if ($pending.Count) {
    Write-Warning "Dienst $name registriert. Quellen noch nicht vollstaendig eingerichtet: $($pending -join ', ')."
}
Write-Output "Dienst $name fuer $user registriert. Nach Pruefung der Rechte starten mit Start-Service -Name $name"
