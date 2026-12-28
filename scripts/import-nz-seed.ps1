#Requires -Version 7
<#
.SYNOPSIS
    Imports local NZ job tracker seed files (jobs-data.js, cover-letters-nz.md,
    screening-answers-nz.md) into a running Job Compass API instance.
#>
[CmdletBinding(SupportsShouldProcess = $true)]
param(
    [Parameter()]
    [string]$BaseUrl = 'http://127.0.0.1:4280',

    [Parameter()]
    [string]$Email = $env:JC_ADMIN_EMAIL,

    [Parameter()]
    [string]$Password = $env:JC_ADMIN_PASSWORD,

    [Parameter()]
    [string]$SeedDir = 'E:\ScrumDrive\orchestration\JOB-NZ-1',

    [Parameter()]
    [switch]$DryRun
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Get-EstimatedJobCount {
    param([Parameter(Mandatory)][string]$RawJs)
    $start = $RawJs.IndexOf('[')
    $end = $RawJs.LastIndexOf(']')
    if ($start -lt 0 -or $end -le $start) {
        return 0
    }
    $jsonSlice = $RawJs.Substring($start, ($end - $start) + 1)
    try {
        $parsed = $jsonSlice | ConvertFrom-Json -Depth 16
        return @($parsed).Count
    }
    catch {
        return 0
    }
}

function Invoke-JobCompassPost {
    param(
        [Parameter(Mandatory)][string]$Url,
        [Parameter(Mandatory)][hashtable]$Body,
        [Parameter()][object]$WebSession,
        [Parameter(Mandatory)][string]$ActionLabel,
        [Parameter(Mandatory)][bool]$IsDryRun
    )

    $jsonPayload = $Body | ConvertTo-Json -Depth 16 -Compress
    $payloadBytes = [System.Text.Encoding]::UTF8.GetByteCount($jsonPayload)

    if ($IsDryRun -or -not $PSCmdlet.ShouldProcess($Url, $ActionLabel)) {
        Write-Host ("[DRY-RUN] POST {0} ({1}, {2} bytes)" -f $Url, $ActionLabel, $payloadBytes)
        return [pscustomobject]@{ dryRun = $true; url = $Url; bytes = $payloadBytes }
    }

    if ($null -ne $WebSession) {
        return Invoke-RestMethod -Method Post -Uri $Url -WebSession $WebSession `
            -ContentType 'application/json; charset=utf-8' -Body $jsonPayload
    }
    return Invoke-RestMethod -Method Post -Uri $Url `
        -ContentType 'application/json; charset=utf-8' -Body $jsonPayload
}

if (-not (Test-Path -LiteralPath $SeedDir -PathType Container)) {
    throw "Seed directory not found: $SeedDir"
}

$jobsFile = Join-Path $SeedDir 'jobs-data.js'
$coverFile = Join-Path $SeedDir 'cover-letters-nz.md'
$screeningFile = Join-Path $SeedDir 'screening-answers-nz.md'

foreach ($required in @($jobsFile, $coverFile, $screeningFile)) {
    if (-not (Test-Path -LiteralPath $required -PathType Leaf)) {
        throw "Required seed file missing: $required"
    }
}

$rawJs = Get-Content -LiteralPath $jobsFile -Raw -Encoding utf8
$coverMd = Get-Content -LiteralPath $coverFile -Raw -Encoding utf8
$screeningMd = Get-Content -LiteralPath $screeningFile -Raw -Encoding utf8
$estimatedJobs = Get-EstimatedJobCount -RawJs $rawJs

$cleanBase = $BaseUrl.TrimEnd('/')
$isDryRun = [bool]$DryRun
$jcSession = $null

if (-not $isDryRun -and -not $WhatIfPreference) {
    if (-not [string]::IsNullOrWhiteSpace($Email) -and -not [string]::IsNullOrWhiteSpace($Password)) {
        $loginBody = @{ email = $Email.Trim(); password = $Password } | ConvertTo-Json -Compress
        $null = Invoke-RestMethod -Method Post -Uri "$cleanBase/api/v1/auth/login" `
            -SessionVariable jcSession `
            -ContentType 'application/json; charset=utf-8' `
            -Body $loginBody
        Write-Host ("Authenticated as {0}" -f $Email.Trim())
    }
    else {
        Write-Warning 'Email/Password not provided; requests will only succeed if JC_DISABLE_AUTH=true on the server.'
    }
}

Write-Host ("Seed dir      : {0}" -f $SeedDir)
Write-Host ("Target server : {0}" -f $cleanBase)
Write-Host ("Estimated jobs: {0}" -f $estimatedJobs)

$jobsRes = Invoke-JobCompassPost `
    -Url "$cleanBase/api/v1/jobs/import" `
    -Body @{ rawJs = $rawJs; defaultCountry = 'NZ' } `
    -WebSession $jcSession `
    -ActionLabel "Import $estimatedJobs NZ jobs" `
    -IsDryRun $isDryRun

$coverRes = Invoke-JobCompassPost `
    -Url "$cleanBase/api/v1/kits/import-markdown" `
    -Body @{ kind = 'cover_letter'; market = 'NZ'; markdown = $coverMd } `
    -WebSession $jcSession `
    -ActionLabel 'Import NZ cover letters' `
    -IsDryRun $isDryRun

$screeningRes = Invoke-JobCompassPost `
    -Url "$cleanBase/api/v1/kits/import-markdown" `
    -Body @{ kind = 'screening_qa'; market = 'NZ'; markdown = $screeningMd } `
    -WebSession $jcSession `
    -ActionLabel 'Import NZ screening Q&A' `
    -IsDryRun $isDryRun

[pscustomobject]@{
    BaseUrl       = $cleanBase
    DryRun        = ($isDryRun -or $WhatIfPreference)
    EstimatedJobs = $estimatedJobs
    JobsImport    = $jobsRes
    CoverImport   = $coverRes
    ScreenImport  = $screeningRes
} | ConvertTo-Json -Depth 6
