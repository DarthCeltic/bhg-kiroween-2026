using System.IO.Pipes;
using System.Net;
using System.Net.Http.Headers;
using System.Net.Sockets;
using System.Text.Json.Nodes;
using System.Text;
using System.Text.Json;
using Microsoft.Web.WebView2.Core;
using Microsoft.Web.WebView2.WinForms;

namespace BHG.AppHost;

internal sealed class MainForm : Form
{
    private const string AppOrigin = "http://localhost:8787";
    private const string BrokerAddress = "127.0.0.1:8787";
    private const int MaximumRequestBodyBytes = 32 * 1024 * 1024;
    private const int MaximumResponseBodyBytes = 32 * 1024 * 1024;

    private static readonly string[] ForwardedRequestHeaders =
    [
        "Accept",
        "Cookie",
        "Content-Type",
        "If-Match",
        "If-None-Match",
        "Origin",
        "Sec-Fetch-Dest",
        "Sec-Fetch-Mode",
        "Sec-Fetch-Site",
    ];

    // These UI-intent and recovery-key headers are forwarded only for their
    // catalogued routes. In particular, recovery keys never pass through the
    // general request-header allowlist or unrelated API requests.
    private static readonly string[] ExplicitOwnerStartedPostPaths =
    [
        "/api/v1/weather/hourly",
        "/api/v1/life-pulse/search",
        "/api/v1/life-pulse/legislation",
        "/api/v1/life-pulse/sports/schedule",
        "/api/v1/life-pulse/sports/results",
        "/api/v1/life-pulse/events",
        "/api/v1/life-pulse/releases",
        "/api/v1/life-pulse/weather-alerts",
        "/api/v1/planning-handoffs/session",
        "/api/v1/planning-handoffs/session/consume",
        "/api/v1/storage/first-run/portable-preflight",
        "/api/v1/storage/first-run/initialize-empty",
    ];

    private static readonly string[] RecoveryKeyPostPaths =
    [
        "/api/v1/storage/first-run/portable-preflight",
        "/api/v1/storage/portable-restore/preview",
        "/api/v1/storage/legacy-zip/preview",
    ];

    private static readonly string[] ForwardedResponseHeaders =
    [
        "Allow",
        "Content-Disposition",
        "Content-Language",
        "Content-Range",
        "ETag",
        "Last-Modified",
        "Location",
        "Retry-After",
        "Set-Cookie",
        "Vary",
    ];

    private readonly string _pipeServerName;
    private readonly string? _acceptanceReportPath;
    private readonly string? _ownerAcceptancePhase;
    private readonly string? _ownerAcceptanceRunID;
    private readonly string? _passportAcceptancePhase;
    private readonly string? _passportAcceptanceRunID;
    private readonly string _userDataFolder;
    private readonly CancellationTokenSource _lifetime = new();
    private readonly HttpClient _broker;
    private readonly WebView2 _webView = new() { Dock = DockStyle.Fill };
    private readonly object _bridgeDiagnosticsLock = new();
    private readonly List<BridgeRequestDiagnostic> _bridgeRequestDiagnostics = [];
    private readonly Label _status = new()
    {
        AutoEllipsis = true,
        Dock = DockStyle.Fill,
        ForeColor = Color.FromArgb(200, 216, 210),
        Text = "Starting the verified local session…",
        TextAlign = ContentAlignment.MiddleLeft,
    };
    private CoreWebView2Environment? _webEnvironment;
    private bool _closing;
    private bool _acceptanceReportStarted;
#if DEBUG
    private string? _ownerVirtualAuthenticatorID;
    private JsonObject? _ownerJourneyFailureDiagnostics;
#endif
    private string? _syntheticPassportCompletionRequestBody;
    private JsonObject? _ownerJourneyEvidence;
    private JsonObject? _ownerReplayEvidence;
    private JsonObject? _cookieBridgeEvidence;
    private string _lastBridgeFailure = "none";
    private string _lastBridgeRequest = "none";
    private string _cookieBridgeBrowserMethod = "not observed";
    private string _cookieBridgeBrowserPath = "not observed";
    private string _cookieBridgeWireMethod = "not observed";
    private string _cookieBridgeWirePath = "not observed";
    private string _workbenchBundleBrowserMethod = "not observed";
    private string _workbenchBundleBrowserPath = "not observed";
    private string _workbenchBundleWireMethod = "not observed";
    private string _workbenchBundleWirePath = "not observed";
    private bool? _lastBrokerConnectionClose;
    private int _pipeConnectCount;
    private int _bridgeRequestID;

    public MainForm(string pipeName, string? acceptanceReportPath)
    {
        _pipeServerName = pipeName[(pipeName.LastIndexOf('\\') + 1)..];
        _acceptanceReportPath = acceptanceReportPath;
        (_ownerAcceptancePhase, _ownerAcceptanceRunID) = ParseOwnerAcceptancePath(acceptanceReportPath);
        (_passportAcceptancePhase, _passportAcceptanceRunID) = ParsePassportAcceptancePath(acceptanceReportPath);
        _userDataFolder = Path.Combine(
            Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData),
            "BHG",
            "WebView2");

        Text = "BHG · Brain Housing Group";
        StartPosition = FormStartPosition.CenterScreen;
        MinimumSize = new Size(760, 560);
        Size = new Size(1240, 860);
        BackColor = Color.FromArgb(13, 28, 25);
        ForeColor = Color.White;

        var heading = new Label
        {
            AutoSize = true,
            Dock = DockStyle.Left,
            Font = new Font("Segoe UI", 11, FontStyle.Bold),
            ForeColor = Color.White,
            Padding = new Padding(18, 0, 14, 0),
            Text = "BHG",
            TextAlign = ContentAlignment.MiddleLeft,
        };
        var statusBar = new Panel
        {
            BackColor = Color.FromArgb(20, 39, 35),
            Dock = DockStyle.Top,
            Height = 48,
            Padding = new Padding(0, 0, 16, 0),
        };
        statusBar.Controls.Add(_status);
        statusBar.Controls.Add(heading);
        Controls.Add(_webView);
        Controls.Add(statusBar);

        var handler = new SocketsHttpHandler
        {
            AllowAutoRedirect = false,
            ConnectTimeout = TimeSpan.FromSeconds(5),
            MaxConnectionsPerServer = 1,
            MaxResponseHeadersLength = 64,
            PooledConnectionIdleTimeout = TimeSpan.FromHours(12),
            UseProxy = false,
            UseCookies = false,
            ConnectCallback = ConnectBrokerPipeAsync,
        };
        _broker = new HttpClient(handler, disposeHandler: true)
        {
            Timeout = TimeSpan.FromMinutes(30),
        };

        Shown += OnShown;
        FormClosed += OnFormClosed;
    }

    private static (string? Phase, string? RunID) ParseOwnerAcceptancePath(string? reportPath)
    {
        if (string.IsNullOrWhiteSpace(reportPath))
        {
            return (null, null);
        }

        var fileName = Path.GetFileName(reportPath);
        foreach (var phase in new[] { "initial", "recovery" })
        {
            var prefix = $"bhg-owner-journey-{phase}-";
            if (!fileName.StartsWith(prefix, StringComparison.OrdinalIgnoreCase) ||
                !fileName.EndsWith(".json", StringComparison.OrdinalIgnoreCase))
            {
                continue;
            }

            var runID = fileName[prefix.Length..^".json".Length];
            if (runID.Length == 32 && runID.All(Uri.IsHexDigit))
            {
                return (phase, runID.ToLowerInvariant());
            }
        }

        return (null, null);
    }

    private static (string? Phase, string? RunID) ParsePassportAcceptancePath(string? reportPath)
    {
        if (string.IsNullOrWhiteSpace(reportPath))
        {
            return (null, null);
        }

        var fileName = Path.GetFileName(reportPath);
        foreach (var phase in new[] { "initial", "recovery" })
        {
            var prefix = $"bhg-passport-restart-{phase}-";
            if (!fileName.StartsWith(prefix, StringComparison.OrdinalIgnoreCase) ||
                !fileName.EndsWith(".json", StringComparison.OrdinalIgnoreCase))
            {
                continue;
            }

            var runID = fileName[prefix.Length..^".json".Length];
            if (runID.Length == 32 && runID.All(Uri.IsHexDigit))
            {
                return (phase, runID.ToLowerInvariant());
            }
        }

        return (null, null);
    }

    private async Task StartPassportAcceptanceObserverAsync()
    {
        if (_passportAcceptancePhase is null || _passportAcceptanceRunID is null || _acceptanceReportPath is null)
        {
            throw new InvalidOperationException("The manual Passport acceptance report identity is incomplete.");
        }

        JsonObject? expectedItem = null;
        JsonObject? expectedPassportActionEvidence = null;
        string expectedETag = string.Empty;
        string expectedPassportActionID = string.Empty;
        if (_passportAcceptancePhase == "recovery")
        {
            var reportDirectory = Path.GetDirectoryName(_acceptanceReportPath)
                ?? throw new InvalidDataException("The Passport acceptance report has no parent directory.");
            var initialReportPath = Path.Combine(reportDirectory, $"bhg-passport-restart-initial-{_passportAcceptanceRunID}.json");
            var initialReport = JsonNode.Parse(await File.ReadAllTextAsync(initialReportPath)) as JsonObject
                ?? throw new InvalidDataException("The first Passport acceptance report is not a JSON object.");
            expectedItem = initialReport["passport_item"] as JsonObject
                ?? throw new InvalidDataException("The first Passport acceptance report did not retain the exact synthetic item.");
            expectedETag = initialReport["passport_etag"]?.GetValue<string>() ?? string.Empty;
            expectedPassportActionID = initialReport["passport_action_id"]?.GetValue<string>() ?? string.Empty;
            expectedPassportActionEvidence = initialReport["passport_action_evidence"] as JsonObject
                ?? throw new InvalidDataException("The first Passport acceptance report did not retain redacted owner-action evidence.");
            if (initialReport["status"]?.GetValue<string>() != "passed" || string.IsNullOrWhiteSpace(expectedETag) ||
                expectedPassportActionID != "bhg.synthetic.passport.restart.v1" ||
                string.IsNullOrWhiteSpace(expectedPassportActionEvidence["credential_sha256"]?.GetValue<string>()))
            {
                throw new InvalidDataException("The first Passport acceptance report is incomplete or blocked.");
            }
        }

        var configuration = JsonSerializer.Serialize(new
        {
            phase = _passportAcceptancePhase,
            run_id = _passportAcceptanceRunID,
            expected_item = expectedItem,
            expected_etag = expectedETag,
            expected_passport_action_id = expectedPassportActionID,
            expected_passport_action_evidence = expectedPassportActionEvidence,
            title = PassportAcceptanceTitle,
            body = PassportAcceptanceBody,
        });
        SetStatus(_passportAcceptancePhase == "initial"
            ? "Manual F14 acceptance: use real Windows Hello or FIDO, then save the exact synthetic Passport note and open its citation."
            : "Manual F14 recovery: use real owner verification if requested, then reopen the exact Passport note and citation.");

        var script = PassportAcceptanceObserverScript.Replace("@@CONFIG@@", configuration, StringComparison.Ordinal);
        await _webView.CoreWebView2.ExecuteScriptAsync(script);
    }

    private const string PassportAcceptanceTitle = "BHG synthetic Passport restart acceptance";
    private const string PassportAcceptanceBody = "Owner-reviewed synthetic wording retained across the packaged service restart.";

    private const string PassportAcceptanceObserverScript = """
        (async()=>{
          const config=@@CONFIG@@;
          const source={
            source_id:"synth-passport-source-001",
            source_kind:"synthetic",
            source_ref:"synth-passport-agreement-001",
            message_ref:"synth-passport-message-001",
            source_text:"Synthetic agreement excerpt: The service term is 30 days, with a written notice requirement.",
            message_text:"Synthetic review message: The service term is 30 days, with a written notice requirement.",
            start_byte:26,
            end_byte:54,
            capture_mode:"owner_selected",
            review_state:"owner_reviewed"
          };
          const encoder=new TextEncoder();
          const toHex=bytes=>Array.from(new Uint8Array(bytes),value=>value.toString(16).padStart(2,"0")).join("");
          const sha256=async value=>toHex(await crypto.subtle.digest("SHA-256",encoder.encode(value)));
          const canonical=value=>Array.isArray(value)?`[${value.map(canonical).join(",")}]`:value&&typeof value==="object"?`{${Object.keys(value).sort().map(key=>`${JSON.stringify(key)}:${canonical(value[key])}`).join(",")}}`:JSON.stringify(value);
          const quoteBytes=encoder.encode(source.message_text).slice(source.start_byte,source.end_byte);
          const quote=new TextDecoder("utf-8",{fatal:true}).decode(quoteBytes);
          const expectedProvenance={
            source_id:source.source_id,source_kind:source.source_kind,source_ref:source.source_ref,message_ref:source.message_ref,
            source_sha256:await sha256(source.source_text),message_sha256:await sha256(source.message_text),
            start_byte:source.start_byte,end_byte:source.end_byte,quote_sha256:await sha256(quote),
            capture_mode:source.capture_mode,review_state:source.review_state
          };
          const notify=value=>chrome.webview.postMessage(JSON.stringify(value));
          const sleep=milliseconds=>new Promise(resolve=>setTimeout(resolve,milliseconds));
          const passportActionID=()=>{
            if(config.phase==="recovery")return config.expected_passport_action_id||"";
            return document.querySelector(".packaged-passport-acceptance__saved")?.dataset.ownerActionId||"";
          };
          const passportActionEvidence=()=>{
            if(config.phase==="recovery")return config.expected_passport_action_evidence||null;
            const value=document.querySelector(".packaged-passport-acceptance__saved")?.dataset.ownerActionEvidence||"";
            try{return value?JSON.parse(value):null;}catch{return null;}
          };
          const deadline=Date.now()+20*60*1000;
          let last={owner_status:null,continuity_status:null,reason:"waiting_for_owner_ceremony_and_exact_synthetic_note"};
          const exactCandidate=item=>{
            if(!item||item.kind!=="note"||!Array.isArray(item.versions)||item.versions.length!==1)return false;
            const version=item.versions[0],provenance=version?.provenance;
            return version?.number===1&&version.title===config.title&&version.body===config.body&&
              canonical(provenance)===canonical(expectedProvenance)&&typeof version.saved_at==="string"&&version.saved_at.length>0;
          };
          const renderedReadback=item=>{
            const card=document.querySelector(".packaged-passport-acceptance__saved");
            if(!card)return false;
            const text=card.innerText||"";
            const actionEvidence=passportActionEvidence();
            if(!actionEvidence||!/^[a-f0-9]{64}$/.test(actionEvidence.action_sha256||"")||
              !/^[a-f0-9]{64}$/.test(actionEvidence.credential_sha256||"")||!actionEvidence.challenge_id)return false;
            if(config.phase==="initial"&&card.dataset.ownerActionId!=="bhg.synthetic.passport.restart.v1")return false;
            if(config.phase==="recovery"&&config.expected_passport_action_id!=="bhg.synthetic.passport.restart.v1")return false;
            return text.includes(item.id)&&text.includes(config.title)&&text.includes(config.body)&&
              text.includes(source.source_id)&&text.includes(source.source_ref)&&text.includes(source.message_ref)&&
              text.includes(expectedProvenance.source_sha256)&&text.includes(expectedProvenance.message_sha256)&&
              text.includes(expectedProvenance.quote_sha256)&&
              text.includes("message UTF-8 bytes 26–54");
          };
          const ownerFields=()=>({
            owner_credential_enrolled:last.owner_credential_enrolled===true,
            owner_synthetic_action_completed:last.owner_synthetic_action_completed===true,
            owner_action_id:last.owner_action_id??""
          });
          const finish=(status,reason,fields={})=>notify({
            status,phase:config.phase,run_id:config.run_id,reason,
            harness_virtual_authenticator_added:false,
            harness_performed_writes:false,
            owner_credential_enrolled:fields.owner_credential_enrolled??false,
            owner_synthetic_action_completed:fields.owner_synthetic_action_completed??false,
            owner_action_id:fields.owner_action_id??"",
            passport_action_id:fields.passport_action_id??passportActionID(),
            passport_action_evidence:fields.passport_action_evidence??passportActionEvidence(),
            passport_http_status:fields.passport_http_status??fields.continuity_http_status??null,
            continuity_http_status:fields.continuity_http_status??null,
            retention:fields.retention??"",
            recovery:fields.recovery??"",
            vault_qualification:fields.vault_qualification??"",
            passport_etag:fields.passport_etag??"",
            passport_item:fields.passport_item??null,
            passport_item_sha256:fields.passport_item_sha256??"",
            rendered_item_and_citation:fields.rendered_item_and_citation??false
          });
          while(Date.now()<deadline){
            try{
              const acceptanceResponse=await fetch("/api/v1/acceptance/passport/restart/status",{method:"GET",credentials:"same-origin",cache:"no-store"});
              if(!acceptanceResponse.ok){finish("blocked","packaged_synthetic_passport_acceptance_route_unavailable",{passport_http_status:acceptanceResponse.status});return;}
              const acceptanceStatus=await acceptanceResponse.json();
              if(acceptanceStatus.available!==true||acceptanceStatus.qualification!=="synthetic_only_unqualified"){
                finish("blocked","packaged_synthetic_passport_acceptance_status_mismatch",{passport_http_status:acceptanceResponse.status});return;
              }
              const ownerResponse=await fetch("/api/v1/owner-verification/status",{method:"GET",credentials:"same-origin",cache:"no-store"});
              last.owner_status=ownerResponse.status;
              if(!ownerResponse.ok){last.reason="owner_status_unavailable";await sleep(1000);continue;}
              const owner=await ownerResponse.json();
              const ownerReady=owner.available===true&&owner.enrolled===true;
              last.owner_credential_enrolled=owner.enrolled===true;
              last.owner_synthetic_action_completed=owner.synthetic_action_completed===true;
              last.owner_action_id=owner.synthetic_action?.action_id??"";
              if(!ownerReady){last.reason="real_owner_credential_not_enrolled";await sleep(1000);continue;}

              const sessionResponse=await fetch("/api/v1/owner-session/status",{method:"GET",credentials:"same-origin",cache:"no-store"});
              if(!sessionResponse.ok||(await sessionResponse.json()).verified!==true){last.reason="fresh_owner_session_required_for_passport_acceptance";await sleep(1000);continue;}

              const listResponse=await fetch("/api/v1/acceptance/passport/restart/readback",{method:"GET",credentials:"same-origin",cache:"no-store"});
              last.continuity_status=listResponse.status;
              if(listResponse.status===401||listResponse.status===403){last.reason="owner_verification_required_for_passport_read";await sleep(1000);continue;}
              if(listResponse.status===503){finish("blocked","persistent_passport_store_unavailable_or_unqualified",{
                ...ownerFields(),
                continuity_http_status:listResponse.status
              });return;}
              if(!listResponse.ok){finish("blocked","passport_readback_http_failure",{
                ...ownerFields(),
                continuity_http_status:listResponse.status
              });return;}
              const snapshot=await listResponse.json();
              const etag=snapshot.etag||"";
              const metadataMatches=snapshot.retention==="persistent_database_candidate_unqualified"&&
                snapshot.recovery==="restart_readback_unqualified"&&snapshot.vault_qualification==="not_qualified";
              if(!metadataMatches){finish("blocked","passport_store_metadata_did_not_match_unqualified_synthetic_candidate",{
                ...ownerFields(),
                continuity_http_status:listResponse.status,retention:snapshot.retention,recovery:snapshot.recovery,
                vault_qualification:snapshot.vault_qualification,passport_etag:etag
              });return;}
              if(!Array.isArray(snapshot.items)){finish("blocked","passport_readback_shape_invalid",{continuity_http_status:listResponse.status});return;}

              let item=null;
              if(config.phase==="initial"){
                const matches=snapshot.items.filter(candidate=>exactCandidate(candidate));
                if(snapshot.items.length>1||matches.length>1){finish("blocked","unexpected_or_duplicate_synthetic_passport_items",{
                  ...ownerFields(),
                  continuity_http_status:listResponse.status,retention:snapshot.retention,recovery:snapshot.recovery,
                  vault_qualification:snapshot.vault_qualification,passport_etag:etag
                });return;}
                item=matches[0]||null;
                if(!item){last.reason=snapshot.items.length===0?"waiting_for_exact_synthetic_passport_note":"existing_items_do_not_match_the_exact_acceptance_fixture";await sleep(1000);continue;}
              }else{
                const prior=config.expected_item;
                item=snapshot.items.find(candidate=>candidate?.id===prior?.id)||null;
                if(!item){last.reason="saved_passport_item_missing_after_restart";await sleep(1000);continue;}
                if(!exactCandidate(item)||canonical(item)!==canonical(prior)||etag!==config.expected_etag){finish("blocked","passport_item_version_citation_or_store_revision_changed_after_restart",{
                  ...ownerFields(),
                  continuity_http_status:listResponse.status,retention:snapshot.retention,recovery:snapshot.recovery,
                  vault_qualification:snapshot.vault_qualification,passport_etag:etag,passport_item:item
                });return;}
              }
              if(snapshot.items.length!==1){finish("blocked","unexpected_passport_item_count",{
                ...ownerFields(),
                continuity_http_status:listResponse.status,retention:snapshot.retention,recovery:snapshot.recovery,
                vault_qualification:snapshot.vault_qualification,passport_etag:etag,passport_item:item
              });return;}
              if(!renderedReadback(item)){last.reason="waiting_for_visible_exact_passport_item_and_citation";await sleep(1000);continue;}
              const itemDigest=await sha256(canonical(item));
              finish("passed","exact_synthetic_passport_item_and_citation_read_back_through_packaged_ui",{
                ...ownerFields(),
                continuity_http_status:listResponse.status,retention:snapshot.retention,recovery:snapshot.recovery,
                vault_qualification:snapshot.vault_qualification,passport_etag:etag,passport_item:item,
                passport_item_sha256:itemDigest,rendered_item_and_citation:true
              });return;
            }catch(error){last.reason="packaged_readback_observer_error";await sleep(1000);}
          }
          finish("blocked",last.reason,{
            owner_credential_enrolled:last.owner_credential_enrolled===true,
            owner_synthetic_action_completed:last.owner_synthetic_action_completed===true,
            owner_action_id:last.owner_action_id??"",continuity_http_status:last.continuity_status
          });
        })()
        """;

#if DEBUG
    private async Task ConfigureSyntheticVirtualAuthenticatorAsync(CoreWebView2 core)
    {
        await core.CallDevToolsProtocolMethodAsync("WebAuthn.enable", "{\"enableUI\":false}");
        var response = await core.CallDevToolsProtocolMethodAsync(
            "WebAuthn.addVirtualAuthenticator",
            "{\"options\":{\"protocol\":\"ctap2\",\"transport\":\"internal\",\"hasResidentKey\":true,\"hasUserVerification\":true,\"isUserVerified\":true,\"automaticPresenceSimulation\":true}}");
        var payload = JsonNode.Parse(response) as JsonObject
            ?? throw new InvalidDataException("WebAuthn.addVirtualAuthenticator returned no result object.");
        _ownerVirtualAuthenticatorID = payload["authenticatorId"]?.GetValue<string>();
        if (string.IsNullOrWhiteSpace(_ownerVirtualAuthenticatorID))
        {
            throw new InvalidDataException("WebAuthn.addVirtualAuthenticator returned no authenticator ID.");
        }
    }

    private async Task DisableSyntheticVirtualAuthenticatorAsync()
    {
        if (_webView.CoreWebView2 is not { } core)
        {
            return;
        }

        if (!string.IsNullOrWhiteSpace(_ownerVirtualAuthenticatorID))
        {
            await core.CallDevToolsProtocolMethodAsync(
                "WebAuthn.removeVirtualAuthenticator",
                JsonSerializer.Serialize(new { authenticatorId = _ownerVirtualAuthenticatorID }));
            _ownerVirtualAuthenticatorID = null;
        }

        await core.CallDevToolsProtocolMethodAsync("WebAuthn.disable", "{}");
    }

    private async Task<JsonObject> RunSyntheticOwnerJourneyAsync()
    {
        var core = _webView.CoreWebView2;
        await InstallOwnerVerificationRequestObserverAsync(core);
        await WaitForScriptConditionAsync(
            "document.querySelector('.wb-owner-verification')?.innerText.includes('Owner credential: not enrolled') === true",
            "initial_unenrolled_owner_status",
            TimeSpan.FromSeconds(20));

        var initialPanel = await ReadOwnerPanelAsync();
        if (!initialPanel.Text.Contains("Set up Windows Hello or a security key", StringComparison.Ordinal))
        {
            throw new InvalidDataException("The rendered owner panel did not expose enrollment for the empty synthetic service store.");
        }

        await WaitForScriptConditionAsync(
            "Array.from(document.querySelectorAll('.wb-owner-verification button')).some(button => button.innerText.trim() === 'Set up Windows Hello or a security key' && !button.disabled)",
            "owner_enrollment_challenge_ready",
            TimeSpan.FromSeconds(20));

        await ClickRenderedButtonAsync("Set up Windows Hello or a security key");
        await WaitForScriptConditionAsync(
            "document.querySelector('.wb-owner-verification')?.innerText.includes('Owner credential: enrolled') === true",
            "ui_enrollment_completed",
            TimeSpan.FromSeconds(30));

        var credentials = await ReadVirtualAuthenticatorCredentialCountAsync(core);
        if (credentials != 1)
        {
            throw new InvalidDataException($"The WebAuthn virtual authenticator retained {credentials} credential(s) after the actual UI enrollment; expected exactly one.");
        }

        // This journey verifies the owner-panel save and its restart receipt.
        // The adjacent Passport link opens a separate service-backed workflow.
        await WaitForScriptConditionAsync(
            "Array.from(document.querySelectorAll('.wb-owner-verification button')).some(button=>button.innerText.trim()==='Prepare this Passport save here' && !button.disabled)",
            "synthetic_passport_prepare_rendered",
            TimeSpan.FromSeconds(15));
        await ClickRenderedButtonAsync("Prepare this Passport save here");
        await WaitForScriptConditionAsync(
            "Array.from(document.querySelectorAll('.wb-owner-action-preview')).some(item=>item.innerText.includes('Confirm this exact Passport save with Windows Hello'))",
            "exact_passport_preview_rendered",
            TimeSpan.FromSeconds(15));

        var passportPreview = await ReadOwnerActionPreviewAsync();
        var expectedSourceRef = "bhg://fixtures/synthetic-agreement/payment-terms-v1";
        var expectedSourceText = "BHG SYNTHETIC AGREEMENT\n2.1 Payment Terms: Payment is due within 30 calendar days after the invoice date.\n";
        var expectedQuote = "Payment is due within 30 calendar days after the invoice date.";
        var expectedSourceSHA256 = Convert.ToHexString(System.Security.Cryptography.SHA256.HashData(Encoding.UTF8.GetBytes(expectedSourceText))).ToLowerInvariant();
        var expectedQuoteSHA256 = Convert.ToHexString(System.Security.Cryptography.SHA256.HashData(Encoding.UTF8.GetBytes(expectedQuote))).ToLowerInvariant();
        var expectedStartByte = Encoding.UTF8.GetByteCount(expectedSourceText[..expectedSourceText.IndexOf(expectedQuote, StringComparison.Ordinal)]);
        var expectedEndByte = expectedStartByte + Encoding.UTF8.GetByteCount(expectedQuote);
        var passportPreviewMatches = passportPreview.Rendered &&
            passportPreview.Text.Contains("bhg.synthetic.passport.save.v1", StringComparison.Ordinal) &&
            passportPreview.Text.Contains("passport.save_synthetic_item", StringComparison.Ordinal) &&
            passportPreview.Text.Contains("bhg-local:synthetic-passport", StringComparison.Ordinal) &&
            passportPreview.Text.Contains("passport.synthetic.payment-term.v1", StringComparison.Ordinal) &&
            passportPreview.Text.Contains(expectedSourceRef, StringComparison.Ordinal) &&
            passportPreview.Text.Contains(expectedSourceSHA256, StringComparison.Ordinal) &&
            passportPreview.Text.Contains(expectedQuote, StringComparison.Ordinal) &&
            passportPreview.Text.Contains($"bytes {expectedStartByte}–{expectedEndByte}", StringComparison.Ordinal) &&
            Convert.ToHexString(System.Security.Cryptography.SHA256.HashData(Encoding.UTF8.GetBytes(passportPreview.Quote))).ToLowerInvariant() == expectedQuoteSHA256;
        if (!passportPreviewMatches)
        {
            throw new InvalidDataException("The rendered Passport preview did not match the fixed synthetic source, quote, citation byte range, and digests.");
        }

        await ClickRenderedButtonAsync("Confirm this exact Passport save with Windows Hello");
        await WaitForScriptConditionAsync(
            "document.querySelector('.wb-owner-verification')?.innerText.includes('Saved synthetic Passport item') === true",
            "synthetic_passport_item_rendered",
            TimeSpan.FromSeconds(30));
        var passportResult = await ReadOwnerPanelAsync();
        if (!passportResult.Text.Contains("synthetic Passport item: saved; restart recovery not verified", StringComparison.Ordinal) ||
            !passportResult.Text.Contains(expectedSourceRef, StringComparison.Ordinal) ||
            !passportResult.Text.Contains(expectedSourceSHA256, StringComparison.Ordinal) ||
            !passportResult.Text.Contains(expectedQuote, StringComparison.Ordinal) ||
            !passportResult.Text.Contains(expectedQuoteSHA256, StringComparison.Ordinal) ||
            !passportResult.Text.Contains($"bytes {expectedStartByte}–{expectedEndByte}", StringComparison.Ordinal))
        {
            throw new InvalidDataException("The rendered Passport panel did not show the exact source-linked item after save.");
        }
        if (string.IsNullOrWhiteSpace(_syntheticPassportCompletionRequestBody))
        {
            throw new InvalidDataException("The browser did not send the synthetic Passport completion request through the packaged bridge.");
        }

        await DisableSyntheticVirtualAuthenticatorAsync();
        return new JsonObject
        {
            ["status"] = "passed",
            ["transport"] = "WebView2 CDP virtual CTAP2 platform authenticator",
            ["physical_owner_presence"] = false,
            ["credential_count_after_enrollment"] = credentials,
            ["rendered_initial_enrollment_available"] = true,
            ["rendered_exact_passport_source_preview"] = passportPreviewMatches,
            ["rendered_passport_item_and_citation_visible"] = true,
            ["passport_completion_request_captured_from_ui_bridge"] = true,
            ["synthetic_passport_item_id"] = "passport.synthetic.payment-term.v1",
            ["synthetic_passport_source_ref"] = expectedSourceRef,
            ["synthetic_passport_source_sha256"] = expectedSourceSHA256,
            ["synthetic_passport_quote"] = expectedQuote,
            ["synthetic_passport_quote_sha256"] = expectedQuoteSHA256,
            ["synthetic_passport_citation_start_byte"] = expectedStartByte,
            ["synthetic_passport_citation_end_byte"] = expectedEndByte,
            ["passport_preview_text"] = passportPreview.Text[..Math.Min(passportPreview.Text.Length, 4096)],
            ["passport_result_text"] = passportResult.Text[..Math.Min(passportResult.Text.Length, 4096)],
        };
    }

    private async Task ClickRenderedButtonAsync(string label)
    {
        var encodedLabel = JsonSerializer.Serialize(label);
        var buttonResult = await ExecuteScriptJsonAsync("""
            (()=>{
              const label=@@BUTTON_LABEL@@;
              const button=Array.from(document.querySelectorAll('button')).find(item=>item.innerText.trim()===label);
              if(!button) return {found:false};
              button.scrollIntoView({block:'center',inline:'nearest'});
              const rect=button.getBoundingClientRect();
              const style=getComputedStyle(button);
              return {found:true,disabled:button.matches(':disabled,[aria-disabled="true"]'),visible:rect.width>0&&rect.height>0&&style.display!=='none'&&style.visibility!=='hidden',x:rect.x+rect.width/2,y:rect.y+rect.height/2};
            })()
            """.Replace("@@BUTTON_LABEL@@", encodedLabel, StringComparison.Ordinal));
        if (buttonResult["found"]?.GetValue<bool>() != true ||
            buttonResult["disabled"]?.GetValue<bool>() == true ||
            buttonResult["visible"]?.GetValue<bool>() != true)
        {
            throw new InvalidDataException($"The rendered owner workflow control {label} was missing, disabled, or not visible.");
        }

        var x = buttonResult["x"]?.GetValue<double>() ?? throw new InvalidDataException("The rendered owner workflow control had no horizontal coordinate.");
        var y = buttonResult["y"]?.GetValue<double>() ?? throw new InvalidDataException("The rendered owner workflow control had no vertical coordinate.");
        await coreInputMouseAsync("mouseMoved", x, y, 0);
        await coreInputMouseAsync("mousePressed", x, y, 1);
        await coreInputMouseAsync("mouseReleased", x, y, 0);
    }

    private Task<string> coreInputMouseAsync(string type, double x, double y, int buttons)
    {
        return _webView.CoreWebView2.CallDevToolsProtocolMethodAsync(
            "Input.dispatchMouseEvent",
            JsonSerializer.Serialize(new { type, x, y, button = "left", buttons, clickCount = type == "mousePressed" ? 1 : 0 }));
    }

    private async Task WaitForScriptConditionAsync(string expression, string stage, TimeSpan timeout)
    {
        var deadline = DateTime.UtcNow + timeout;
        while (DateTime.UtcNow < deadline)
        {
            var result = await _webView.CoreWebView2.ExecuteScriptAsync($"Boolean({expression})");
            if (JsonDocument.Parse(result).RootElement.GetBoolean())
            {
                return;
            }
            await Task.Delay(150);
        }

        await CaptureOwnerJourneyFailureDiagnosticsAsync(stage);
        throw new TimeoutException($"Packaged owner UI acceptance timed out at stage {stage}.");
    }

    private static async Task InstallOwnerVerificationRequestObserverAsync(CoreWebView2 core)
    {
        const string script = """
            (()=>{
              if (window.__bhgOwnerVerificationFetchObserver) return true;
              const state = { requests: [] };
              Object.defineProperty(window, '__bhgOwnerVerificationFetchObserver', { value: state, configurable: false });
              const originalFetch = window.fetch.bind(window);
              window.fetch = async (input, init) => {
                const rawURL = input instanceof Request ? input.url : String(input);
                let url;
                try { url = new URL(rawURL, window.location.href); }
                catch { return originalFetch(input, init); }
                if (!url.pathname.startsWith('/api/v1/owner-verification/')) return originalFetch(input, init);
                const method = String((init && init.method) || (input instanceof Request ? input.method : 'GET')).toUpperCase();
                const started = performance.now();
                try {
                  const response = await originalFetch(input, init);
                  state.requests.push({ method, path: url.pathname, status: response.status, duration_ms: Math.round(performance.now() - started) });
                  return response;
                } catch (error) {
                  state.requests.push({ method, path: url.pathname, status: null, duration_ms: Math.round(performance.now() - started), error: String(error).slice(0, 192) });
                  throw error;
                }
              };
              return true;
            })()
            """;
        var result = await core.ExecuteScriptAsync(script);
        if (!string.Equals(result, "true", StringComparison.Ordinal))
        {
            throw new InvalidDataException("The acceptance host could not install its owner-verification request observer.");
        }
    }

    private async Task CaptureOwnerJourneyFailureDiagnosticsAsync(string stage)
    {
        try
        {
            var script = """
                (()=>{
                  const panel = document.querySelector('.wb-owner-verification');
                  const rect = panel?.getBoundingClientRect();
                  const style = panel ? getComputedStyle(panel) : null;
                  const observer = window.__bhgOwnerVerificationFetchObserver;
                  return {
                    wait_stage: @@STAGE@@,
                    page: location.origin + location.pathname,
                    ready_state: document.readyState,
                    visibility_state: document.visibilityState,
                    owner_panel_present: !!panel,
                    owner_panel_rendered: !!rect && rect.width > 0 && rect.height > 0 && !!style && style.display !== 'none' && style.visibility !== 'hidden',
                    owner_panel_text: (panel?.innerText ?? '').slice(0, 3072),
                    owner_alerts: Array.from(panel?.querySelectorAll('[role="alert"], .wb-alert.error, .wb-owner-state-recovery') ?? []).map(node => (node.innerText || '').slice(0, 512)).slice(0, 6),
                    owner_buttons: Array.from(panel?.querySelectorAll('button') ?? []).map(button => ({ text: (button.innerText || '').trim().slice(0, 128), disabled: button.disabled })).slice(0, 8),
                    owner_verification_requests: (observer?.requests ?? []).slice(-12),
                    webauthn_available: !!(navigator.credentials && navigator.credentials.create && navigator.credentials.get),
                    active_element_tag: document.activeElement?.tagName ?? ''
                  };
                })()
                """.Replace("@@STAGE@@", JsonSerializer.Serialize(stage), StringComparison.Ordinal);
            var diagnostics = await ExecuteScriptJsonAsync(script);
            try
            {
                diagnostics["virtual_authenticator_credential_count"] = await ReadVirtualAuthenticatorCredentialCountAsync(_webView.CoreWebView2);
            }
            catch (Exception exception)
            {
                diagnostics["virtual_authenticator_diagnostic_error"] = $"{exception.GetType().Name}/0x{exception.HResult:x8}";
            }
            _ownerJourneyFailureDiagnostics = diagnostics;
        }
        catch (Exception exception)
        {
            _ownerJourneyFailureDiagnostics = new JsonObject
            {
                ["wait_stage"] = stage,
                ["diagnostic_capture_error"] = $"{exception.GetType().Name}/0x{exception.HResult:x8}",
            };
        }
    }

    private async Task<JsonObject> ExecuteScriptJsonAsync(string script)
    {
        var result = await _webView.CoreWebView2.ExecuteScriptAsync(script);
        return JsonNode.Parse(result) as JsonObject
            ?? throw new InvalidDataException("Packaged owner UI script returned a non-object result.");
    }

    private async Task<int> ReadVirtualAuthenticatorCredentialCountAsync(CoreWebView2 core)
    {
        var result = await core.CallDevToolsProtocolMethodAsync(
            "WebAuthn.getCredentials",
            JsonSerializer.Serialize(new { authenticatorId = _ownerVirtualAuthenticatorID }));
        var response = JsonNode.Parse(result) as JsonObject;
        return response?["credentials"]?.AsArray().Count ?? 0;
    }

    private async Task<(bool Rendered, string Text)> ReadOwnerPanelAsync()
    {
        var value = await ExecuteScriptJsonAsync("""
            (()=>{
              const panel=document.querySelector('.wb-owner-verification');
              if(!panel) return {rendered:false,text:''};
              const rect=panel.getBoundingClientRect(), style=getComputedStyle(panel);
              return {rendered:rect.width>0&&rect.height>0&&style.display!=='none'&&style.visibility!=='hidden',text:(panel.innerText||'').slice(0,8192)};
            })()
            """);
        return (value["rendered"]?.GetValue<bool>() == true, value["text"]?.GetValue<string>() ?? string.Empty);
    }

    private async Task<(bool Rendered, string Text, string Quote)> ReadOwnerActionPreviewAsync()
    {
        var value = await ExecuteScriptJsonAsync("""
            (()=>{
              const preview=Array.from(document.querySelectorAll('.wb-owner-action-preview'))
                .find(item=>item.innerText.includes('Confirm this exact Passport save with Windows Hello'));
              if(!preview) return {rendered:false,text:'',quote:''};
              const rect=preview.getBoundingClientRect(), style=getComputedStyle(preview);
              const label=Array.from(preview.querySelectorAll('dt')).find(item=>item.innerText.trim()==='Quoted passage');
              return {rendered:rect.width>0&&rect.height>0&&style.display!=='none'&&style.visibility!=='hidden',
                text:(preview.innerText||'').slice(0,8192),quote:label?.nextElementSibling?.innerText?.trim()||''};
            })()
            """);
        return (value["rendered"]?.GetValue<bool>() == true, value["text"]?.GetValue<string>() ?? string.Empty,
            value["quote"]?.GetValue<string>() ?? string.Empty);
    }

    private static bool IsCookieBridgeAcceptancePath(string? reportPath)
    {
        return !string.IsNullOrWhiteSpace(reportPath) &&
            Path.GetFileName(reportPath).StartsWith("bhg-ui-acceptance-", StringComparison.OrdinalIgnoreCase);
    }

    private bool IsCookieBridgeAcceptance() => IsCookieBridgeAcceptancePath(_acceptanceReportPath);

    private async Task<JsonObject> RunCookieBridgeProbeAsync()
    {
        const string script = """
            (async()=>{
              const name='bhg_cookie_probe_'+crypto.randomUUID().replaceAll('-','');
              const firstURL=`/api/v1/_acceptance/cookie-bridge?name=${encodeURIComponent(name)}&phase=first`;
              const secondURL=`/api/v1/_acceptance/cookie-bridge?name=${encodeURIComponent(name)}&phase=second`;
              const readJSON=(response,phase)=>response.text().then(text=>{
                try { return JSON.parse(text); }
                catch(error) {
                  throw new Error(`${phase}: status=${response.status}; content_type=${response.headers.get('content-type')||''}; body_prefix=${JSON.stringify(text.slice(0,128))}; parse=${String(error).slice(0,128)}`);
                }
              });
              document.cookie=`${name}=request-cookie; Path=/; Secure; SameSite=Strict`;
              let phase='first';
              try {
                const rejectedHeaders={"X-BHG-Owner-Started":"true","X-BHG-Recovery-Key":"a".repeat(64)};
                const first=await fetch(firstURL,{credentials:'same-origin',cache:'no-store',headers:rejectedHeaders});
                const firstBody=await readJSON(first,phase);
                phase='second';
                const second=await fetch(secondURL,{credentials:'same-origin',cache:'no-store',headers:rejectedHeaders});
                const secondBody=await readJSON(second,phase);
                phase='weather_explicit_read';
                const weather=await fetch('/api/v1/weather/hourly',{method:'POST',credentials:'same-origin',cache:'no-store',headers:{Accept:'application/json','Content-Type':'application/json','X-BHG-Owner-Started':'true'},body:JSON.stringify({latitude:38.8977,longitude:-77.0365})});
                const weatherBody=await readJSON(weather,phase);
                phase='first_run_archive_preflight';
                const preflight=await fetch('/api/v1/storage/first-run/portable-preflight',{method:'POST',credentials:'same-origin',cache:'no-store',headers:{Accept:'application/json','Content-Type':'application/vnd.bhg.portable-recovery','X-BHG-Owner-Started':'true','X-BHG-Recovery-Key':'a'.repeat(64)},body:'synthetic-archive-sentinel'});
                const preflightBody=await readJSON(preflight,phase);
                phase='first_run_empty_initialization';
                const initialize=await fetch('/api/v1/storage/first-run/initialize-empty',{method:'POST',credentials:'same-origin',cache:'no-store',headers:{Accept:'application/json','Content-Type':'application/json','X-BHG-Owner-Started':'true','X-BHG-Recovery-Key':'a'.repeat(64)},body:JSON.stringify({confirmation:'INITIALIZE NEW EMPTY VAULT'})});
                const initializeBody=await readJSON(initialize,phase);
                window.__bhgCookieBridgeEvidence={
                  first_status:first.status,
                  second_status:second.status,
                  request_cookie_forwarded:firstBody.request_cookie_received===true,
                  set_cookie_round_trip:secondBody.http_only_cookie_received===true,
                  http_only_cookie_hidden:!document.cookie.includes(`${name}_http_only=`),
                  unrelated_owner_started_blocked:firstBody.owner_started_header_blocked===true&&secondBody.owner_started_header_blocked===true,
                  unrelated_recovery_key_blocked:firstBody.recovery_key_header_blocked===true&&secondBody.recovery_key_header_blocked===true,
                  weather_status:weather.status,
                  weather_owner_started_forwarded:weatherBody.owner_started_forwarded===true,
                  weather_request_body_forwarded:weatherBody.request_body_forwarded===true,
                  weather_external_provider_traffic:weatherBody.external_provider_traffic===true,
                  preflight_status:preflight.status,
                  preflight_owner_started_forwarded:preflightBody.owner_started_forwarded===true,
                  preflight_recovery_key_forwarded:preflightBody.recovery_key_forwarded===true,
                  initialize_status:initialize.status,
                  initialize_owner_started_forwarded:initializeBody.owner_started_forwarded===true,
                  initialize_recovery_key_blocked:initializeBody.recovery_key_header_blocked===true
                };
              } catch(error) {
                window.__bhgCookieBridgeEvidence={phase,error:String(error).slice(0,256)};
              } finally {
                document.cookie=`${name}=; Path=/; Max-Age=0; Secure; SameSite=Strict`;
              }
            })()
            """;
        await _webView.CoreWebView2.ExecuteScriptAsync(script);
        await WaitForScriptConditionAsync("window.__bhgCookieBridgeEvidence !== undefined", "cookie_bridge_round_trip", TimeSpan.FromSeconds(15));
        var evidence = await ExecuteScriptJsonAsync("window.__bhgCookieBridgeEvidence");
        _cookieBridgeEvidence = (JsonObject)evidence.DeepClone();
        if (evidence["first_status"]?.GetValue<int>() != (int)HttpStatusCode.OK ||
            evidence["second_status"]?.GetValue<int>() != (int)HttpStatusCode.OK ||
            evidence["request_cookie_forwarded"]?.GetValue<bool>() != true ||
            evidence["set_cookie_round_trip"]?.GetValue<bool>() != true ||
            evidence["http_only_cookie_hidden"]?.GetValue<bool>() != true ||
            evidence["unrelated_owner_started_blocked"]?.GetValue<bool>() != true ||
            evidence["unrelated_recovery_key_blocked"]?.GetValue<bool>() != true ||
            evidence["weather_status"]?.GetValue<int>() != (int)HttpStatusCode.OK ||
            evidence["weather_owner_started_forwarded"]?.GetValue<bool>() != true ||
            evidence["weather_request_body_forwarded"]?.GetValue<bool>() != true ||
            evidence["weather_external_provider_traffic"]?.GetValue<bool>() != false ||
            evidence["preflight_status"]?.GetValue<int>() != (int)HttpStatusCode.OK ||
            evidence["preflight_owner_started_forwarded"]?.GetValue<bool>() != true ||
            evidence["preflight_recovery_key_forwarded"]?.GetValue<bool>() != true ||
            evidence["initialize_status"]?.GetValue<int>() != (int)HttpStatusCode.OK ||
            evidence["initialize_owner_started_forwarded"]?.GetValue<bool>() != true ||
            evidence["initialize_recovery_key_blocked"]?.GetValue<bool>() != true)
        {
            throw new InvalidDataException(
                $"The packaged WebView2 cookie bridge probe did not pass: {evidence.ToJsonString()}; " +
                $"last_bridge_failure={_lastBridgeFailure}; last_bridge_request={_lastBridgeRequest}; " +
                $"pipe_connects={Volatile.Read(ref _pipeConnectCount)}.");
        }
        return evidence;
    }

    private string OwnerReplayFixturePath()
    {
        if (string.IsNullOrWhiteSpace(_acceptanceReportPath) || string.IsNullOrWhiteSpace(_ownerAcceptanceRunID))
        {
            throw new InvalidOperationException("A validated owner workflow acceptance report is required for replay evidence.");
        }
        return Path.Combine(
            Path.GetDirectoryName(_acceptanceReportPath)!,
            $"bhg-owner-journey-replay-{_ownerAcceptanceRunID}.json");
    }

    private async Task RetainOwnerReplayFixtureAsync()
    {
        if (string.IsNullOrWhiteSpace(_syntheticPassportCompletionRequestBody))
        {
            throw new InvalidDataException("The exact synthetic Passport completion request was not captured from the rendered UI.");
        }
        var passportRequest = JsonNode.Parse(_syntheticPassportCompletionRequestBody) as JsonObject
            ?? throw new InvalidDataException("The captured synthetic Passport completion body was not a JSON object.");
        if (string.IsNullOrWhiteSpace(passportRequest["ceremony_id"]?.GetValue<string>()) || passportRequest["assertion"] is not JsonObject)
        {
            throw new InvalidDataException("The captured synthetic Passport completion request had no ceremony or WebAuthn assertion.");
        }

        var fixturePath = OwnerReplayFixturePath();
        await using var stream = new FileStream(fixturePath, FileMode.CreateNew, FileAccess.Write, FileShare.None);
        await JsonSerializer.SerializeAsync(stream, new { synthetic_passport_request_body = _syntheticPassportCompletionRequestBody });
    }

    private async Task<JsonObject> ReplaySyntheticPassportSaveAsync()
    {
        var fixturePath = OwnerReplayFixturePath();
        var stage = "read_replay_fixture";
        var totalStarted = DateTime.UtcNow;
        var stageStarted = DateTime.UtcNow;
        int? replayStatus = null;
        double? replayElapsedMilliseconds = null;
        try
        {
            var fixture = JsonNode.Parse(await File.ReadAllTextAsync(fixturePath)) as JsonObject
                ?? throw new InvalidDataException("The prior synthetic Passport replay fixture was not a JSON object.");
            stage = "validate_replay_fixture";
            stageStarted = DateTime.UtcNow;
            var passportRequestBody = fixture["synthetic_passport_request_body"]?.GetValue<string>();
            if (string.IsNullOrWhiteSpace(passportRequestBody))
            {
                throw new InvalidDataException("The prior synthetic Passport replay fixture was empty.");
            }

            var replayTarget = AppOrigin + "/api/v1/owner-verification/synthetic-passport/complete";
            stage = "read_webview2_service_cookie";
            stageStarted = DateTime.UtcNow;
            var cookies = await _webView.CoreWebView2.CookieManager.GetCookiesAsync(replayTarget);
            var cookieHeader = string.Join("; ", cookies.Select(cookie => $"{cookie.Name}={cookie.Value}"));
            stage = "send_exact_passport_completion_replay";
            stageStarted = DateTime.UtcNow;
            using (var replayTimeout = new CancellationTokenSource(TimeSpan.FromSeconds(15)))
            using (var replayRequest = CreateAcceptanceBrokerRequest(
                HttpMethod.Post,
                "/api/v1/owner-verification/synthetic-passport/complete",
                cookieHeader,
                Encoding.UTF8.GetBytes(passportRequestBody)))
            using (var replayResponse = await _broker.SendAsync(replayRequest, HttpCompletionOption.ResponseHeadersRead, replayTimeout.Token))
            {
                replayStatus = (int)replayResponse.StatusCode;
                replayElapsedMilliseconds = (DateTime.UtcNow - stageStarted).TotalMilliseconds;
            }

            stage = "read_owner_passport_after_replay";
            stageStarted = DateTime.UtcNow;
            using var statusTimeout = new CancellationTokenSource(TimeSpan.FromSeconds(15));
            using var statusRequest = CreateAcceptanceBrokerRequest(
                HttpMethod.Get,
                "/api/v1/owner-verification/status",
                cookieHeader,
                null);
            using var statusResponse = await _broker.SendAsync(statusRequest, HttpCompletionOption.ResponseHeadersRead, statusTimeout.Token);
            using var statusStream = await statusResponse.Content.ReadAsStreamAsync(statusTimeout.Token);
            var statusBytes = await ReadBoundedAsync(
                statusStream,
                MaximumResponseBodyBytes,
                statusTimeout.Token);
            var ownerStatus = JsonNode.Parse(statusBytes) as JsonObject
                ?? throw new InvalidDataException("The post-replay Passport status was not a JSON object.");
            var passportItem = ownerStatus["synthetic_passport_item"] as JsonObject
                ?? throw new InvalidDataException("The service did not return the saved synthetic Passport item after restart.");
            var passportCitation = passportItem["citation"] as JsonObject
                ?? throw new InvalidDataException("The recovered Passport item did not include its citation.");
            var passportItemID = passportItem["item_id"]?.GetValue<string>() ?? string.Empty;
            var passportSourceRef = passportItem["source_ref"]?.GetValue<string>() ?? string.Empty;
            var passportSourceSHA256 = passportItem["source_sha256"]?.GetValue<string>() ?? string.Empty;
            var passportQuote = passportCitation["quote"]?.GetValue<string>() ?? string.Empty;
            var passportQuoteSHA256 = passportCitation["quote_sha256"]?.GetValue<string>() ?? string.Empty;
            var passportStartByte = passportCitation["start_byte"]?.GetValue<int>() ?? -1;
            var passportEndByte = passportCitation["end_byte"]?.GetValue<int>() ?? -1;
            const string expectedPassportSourceText = "BHG SYNTHETIC AGREEMENT\n2.1 Payment Terms: Payment is due within 30 calendar days after the invoice date.\n";
            const string expectedPassportQuote = "Payment is due within 30 calendar days after the invoice date.";
            var expectedPassportSourceSHA256 = Convert.ToHexString(System.Security.Cryptography.SHA256.HashData(Encoding.UTF8.GetBytes(expectedPassportSourceText))).ToLowerInvariant();
            var expectedPassportQuoteSHA256 = Convert.ToHexString(System.Security.Cryptography.SHA256.HashData(Encoding.UTF8.GetBytes(expectedPassportQuote))).ToLowerInvariant();
            var expectedPassportStartByte = Encoding.UTF8.GetByteCount(expectedPassportSourceText[..expectedPassportSourceText.IndexOf(expectedPassportQuote, StringComparison.Ordinal)]);
            var expectedPassportEndByte = expectedPassportStartByte + Encoding.UTF8.GetByteCount(expectedPassportQuote);
            var passportSectionLabel = passportCitation["section_label"]?.GetValue<string>() ?? string.Empty;
            var passportItemText = passportItem["text"]?.GetValue<string>() ?? string.Empty;
            var passportTitle = passportItem["title"]?.GetValue<string>() ?? string.Empty;
            var recoveredPassport = (JsonObject)passportItem.DeepClone();
            if (replayStatus != (int)HttpStatusCode.Conflict || statusResponse.StatusCode != HttpStatusCode.OK ||
                passportItemID != "passport.synthetic.payment-term.v1" ||
                passportTitle != "Payment term from synthetic agreement" ||
                passportItemText != expectedPassportQuote ||
                passportSourceRef != "bhg://fixtures/synthetic-agreement/payment-terms-v1" ||
                passportSourceSHA256 != expectedPassportSourceSHA256 || passportQuote != expectedPassportQuote ||
                passportQuoteSHA256 != expectedPassportQuoteSHA256 || passportSectionLabel != "2.1 Payment Terms" ||
                passportStartByte != expectedPassportStartByte || passportEndByte != expectedPassportEndByte)
            {
                throw new InvalidDataException($"Post-restart Passport replay/recovery failed: replay={replayStatus}; status={(int)statusResponse.StatusCode}; item={passportItemID}; source={passportSourceRef}; citation={passportStartByte}..{passportEndByte}.");
            }

            return new JsonObject
            {
                ["status"] = "passed",
                ["request_source"] = "captured synthetic Passport completion body from rendered UI; replayed after service restart through the packaged broker",
                ["http_status"] = replayStatus,
                ["replay_rejected"] = true,
                ["passport_replay_http_status"] = replayStatus,
                ["passport_replay_rejected"] = true,
                ["status_after_replay"] = (int)statusResponse.StatusCode,
                ["passport_status_after_replay"] = (int)statusResponse.StatusCode,
                ["service_cookie_count"] = cookies.Count,
                ["passport_item_id_after_restart"] = passportItemID,
                ["passport_source_ref_after_restart"] = passportSourceRef,
                ["passport_source_sha256_after_restart"] = passportSourceSHA256,
                ["passport_quote_after_restart"] = passportQuote,
                ["passport_quote_sha256_after_restart"] = passportQuoteSHA256,
                ["passport_citation_start_byte_after_restart"] = passportStartByte,
                ["passport_citation_end_byte_after_restart"] = passportEndByte,
                ["synthetic_passport_item_after_restart"] = recoveredPassport,
            };
        }
        catch (Exception exception)
        {
            var stageElapsedMilliseconds = (DateTime.UtcNow - stageStarted).TotalMilliseconds;
            var totalElapsedMilliseconds = (DateTime.UtcNow - totalStarted).TotalMilliseconds;
            var replayStatusText = replayStatus?.ToString() ?? "unavailable";
            var replayElapsedText = replayElapsedMilliseconds?.ToString("F0") ?? "unavailable";
            var message = exception.Message.Replace('\r', ' ').Replace('\n', ' ');
            throw new InvalidOperationException(
                $"Post-restart synthetic Passport replay failed at stage '{stage}' after {stageElapsedMilliseconds:F0} ms in stage " +
                $"({totalElapsedMilliseconds:F0} ms total); replay_status={replayStatusText}; replay_elapsed_ms={replayElapsedText}; " +
                $"exception={exception.GetType().Name}/0x{exception.HResult:x8}; message={message[..Math.Min(message.Length, 384)]}",
                exception);
        }
        finally
        {
            if (File.Exists(fixturePath))
            {
                File.Delete(fixturePath);
            }
        }
    }

    private static HttpRequestMessage CreateAcceptanceBrokerRequest(HttpMethod method, string path, string cookieHeader, byte[]? body)
    {
        var request = new HttpRequestMessage(method, new UriBuilder(Uri.UriSchemeHttp, "127.0.0.1", 8787) { Path = path }.Uri)
        {
            Version = HttpVersion.Version11,
            VersionPolicy = HttpVersionPolicy.RequestVersionExact,
        };
        request.Headers.Host = BrokerAddress;
        request.Headers.TryAddWithoutValidation("Origin", AppOrigin);
        request.Headers.Accept.Add(new MediaTypeWithQualityHeaderValue("application/json"));
        // The Go broker retires an idle HTTP connection before re-arming the
        // single named-pipe instance. Tell HttpClient to discard this pipe
        // stream with each response so its pool cannot reuse a stale handle.
        request.Headers.ConnectionClose = true;
        if (!string.IsNullOrWhiteSpace(cookieHeader))
        {
            request.Headers.TryAddWithoutValidation("Cookie", cookieHeader);
        }
        if (body is not null)
        {
            request.Content = new ByteArrayContent(body);
            request.Content.Headers.ContentType = MediaTypeHeaderValue.Parse("application/json");
        }
        return request;
    }
#endif

    private async void OnShown(object? sender, EventArgs eventArgs)
    {
        try
        {
            Directory.CreateDirectory(_userDataFolder);
            _webEnvironment = await CoreWebView2Environment.CreateAsync(userDataFolder: _userDataFolder);
            await _webView.EnsureCoreWebView2Async(_webEnvironment);

            var core = _webView.CoreWebView2;
            core.Settings.AreDevToolsEnabled = false;
            core.Settings.AreDefaultContextMenusEnabled = false;
            core.Settings.AreDefaultScriptDialogsEnabled = false;
            core.Settings.IsStatusBarEnabled = false;
            core.Settings.IsWebMessageEnabled = _acceptanceReportPath is not null;
            core.AddWebResourceRequestedFilter("*", CoreWebView2WebResourceContext.All);
            core.WebResourceRequested += OnWebResourceRequested;
            core.NavigationStarting += OnNavigationStarting;
            core.NewWindowRequested += OnNewWindowRequested;
            core.PermissionRequested += OnPermissionRequested;
            core.ProcessFailed += OnWebViewProcessFailed;
            core.NavigationCompleted += OnNavigationCompleted;
            if (_acceptanceReportPath is not null)
            {
                core.WebMessageReceived += OnWebMessageReceived;
            }

#if DEBUG
            if (_ownerAcceptancePhase == "initial")
            {
                await ConfigureSyntheticVirtualAuthenticatorAsync(core);
            }
#endif

#if DEBUG
            if (_acceptanceReportPath is not null && _passportAcceptancePhase is null)
            {
                Opacity = 0.01;
                ShowInTaskbar = false;
                WindowState = FormWindowState.Minimized;
            }
#endif

            SetStatus("Connected to the local BHG host. External network requests are blocked.");
            var startPath = _acceptanceReportPath is null
                ? "/commitments/"
                : "/commitments/?view=workbench&bhg-acceptance-harness=1";
            core.Navigate(AppOrigin + startPath);
        }
        catch (Exception exception)
        {
            SetStatus("BHG could not start its local UI. Close and reopen the installed app.");
            if (_acceptanceReportPath is not null)
            {
                var failure = new JsonObject
                {
                    ["error"] = "packaged UI host initialization failed",
                    ["failureStage"] = _ownerAcceptancePhase == "initial" ? "virtual_authenticator_setup_or_host_initialization" : "host_initialization",
                    ["exceptionType"] = exception.GetType().FullName,
                    ["exceptionHResult"] = exception.HResult,
                    ["exceptionMessage"] = exception.Message,
                };
                await FinishAcceptanceReportAsync(failure.ToJsonString());
                return;
            }
            MessageBox.Show(
                this,
                "The local app host could not initialize. Check that Microsoft Edge WebView2 Runtime is installed, then reopen BHG.",
                "BHG could not start",
                MessageBoxButtons.OK,
                MessageBoxIcon.Error);
            Close();
        }
    }

    private async void OnWebResourceRequested(object? sender, CoreWebView2WebResourceRequestedEventArgs eventArgs)
    {
        var deferral = eventArgs.GetDeferral();
        var diagnostic = CreateBridgeRequestDiagnostic(eventArgs.Request);
        try
        {
            _lastBridgeRequest = diagnostic?.Path ?? "acceptance_diagnostics_disabled";
            if (Uri.TryCreate(eventArgs.Request.Uri, UriKind.Absolute, out var acceptanceUri) &&
                string.Equals(acceptanceUri.AbsolutePath, "/api/v1/_acceptance/cookie-bridge", StringComparison.Ordinal))
            {
                _cookieBridgeBrowserMethod = eventArgs.Request.Method;
                _cookieBridgeBrowserPath = acceptanceUri.AbsolutePath;
            }
            else if (acceptanceUri is not null && IsWorkbenchBundlePath(acceptanceUri.AbsolutePath))
            {
                _workbenchBundleBrowserMethod = eventArgs.Request.Method;
                _workbenchBundleBrowserPath = acceptanceUri.AbsolutePath;
            }
            if (!Uri.TryCreate(eventArgs.Request.Uri, UriKind.Absolute, out var uri) ||
                !string.Equals(uri.Scheme, Uri.UriSchemeHttp, StringComparison.OrdinalIgnoreCase) ||
                !string.Equals(uri.Host, "localhost", StringComparison.OrdinalIgnoreCase) ||
                uri.UserInfo.Length != 0 || uri.Port != 8787)
            {
                if (diagnostic is not null) diagnostic.Stage = "origin_validation_failed";
                eventArgs.Response = CreateResponse(
                    "External requests are disabled in this BHG session.",
                    HttpStatusCode.Forbidden,
                    "text/plain; charset=utf-8");
                SetStatus("Blocked a request outside the BHG local app origin.");
                return;
            }

            if (diagnostic is not null) diagnostic.Stage = "forward_to_broker";
            var responseRead = await ForwardAndReadBrokerResponseAsync(eventArgs.Request, uri, _lifetime.Token, diagnostic);
            using var responseLease = responseRead.Lease;
            var response = responseLease.Response;
            _lastBrokerConnectionClose = response.Headers.ConnectionClose;
            var body = responseRead.Body;
            if (diagnostic is not null) diagnostic.Stage = "create_webview_response";
            var responseStream = new MemoryStream(body, writable: false);
            eventArgs.Response = _webEnvironment!.CreateWebResourceResponse(
                responseStream,
                (int)response.StatusCode,
                response.ReasonPhrase ?? "OK",
                BuildResponseHeaders(response, body.Length));

            if (response.StatusCode == HttpStatusCode.ServiceUnavailable || response.StatusCode == HttpStatusCode.BadGateway)
            {
                SetStatus("The local BHG service is unavailable. Close and reopen the installed app to reconnect.");
            }
            if (diagnostic is not null) diagnostic.Stage = "completed";
        }
        catch (OperationCanceledException exception)
        {
            RecordBridgeException(diagnostic, exception);
            _lastBridgeFailure = $"{nameof(OperationCanceledException)}/request={diagnostic?.Path ?? "unknown"}/pipe-connects={Volatile.Read(ref _pipeConnectCount)}/host-canceled={_lifetime.IsCancellationRequested}";
            eventArgs.Response = CreateResponse("The local BHG request was canceled.", HttpStatusCode.ServiceUnavailable, "text/plain; charset=utf-8");
        }
        catch (Exception exception)
        {
            RecordBridgeException(diagnostic, exception);
            var requestError = exception is HttpRequestException httpRequestException ? httpRequestException.HttpRequestError.ToString() : "none";
            var innerError = exception.InnerException is HttpIOException httpIOException ? httpIOException.HttpRequestError.ToString() : "none";
            _lastBridgeFailure = $"{exception.GetType().Name}/{exception.InnerException?.GetType().Name ?? "none"}/{exception.HResult}/http={requestError}/inner_http={innerError}/request={diagnostic?.Path ?? "unknown"}";
            SetStatus("The local BHG connection failed. Close and reopen the installed app to recover.");
            eventArgs.Response = CreateResponse("The verified local connection is unavailable.", HttpStatusCode.ServiceUnavailable, "text/plain; charset=utf-8");
        }
        finally
        {
            RetainBridgeRequestDiagnostic(diagnostic);
            deferral.Complete();
        }
    }

    private async Task<BrokerResponseRead> ForwardAndReadBrokerResponseAsync(
        CoreWebView2WebResourceRequest browserRequest,
        Uri browserUri,
        CancellationToken cancellationToken,
        BridgeRequestDiagnostic? diagnostic)
    {
        var responseLease = await ForwardToBrokerAsync(browserRequest, browserUri, cancellationToken, diagnostic);
        try
        {
            var body = await ReadBrokerResponseBodyAsync(responseLease.Response, cancellationToken, diagnostic);
            return new BrokerResponseRead(responseLease, body);
        }
        catch (HttpIOException exception) when (IsRetryableStaticAssetResponse(browserRequest, browserUri, exception))
        {
            if (diagnostic is not null)
            {
                diagnostic.AssetRetryAttempts = 1;
                diagnostic.AssetRetryReason = exception.HttpRequestError.ToString();
                diagnostic.FirstAttemptResponseStatus = diagnostic.ResponseStatus;
                diagnostic.FirstAttemptResponseContentLength = diagnostic.ResponseContentLength;
                diagnostic.FirstAttemptResponseBytesRead = diagnostic.ResponseBytesRead;
                diagnostic.FirstAttemptExceptionType = exception.GetType().Name;
                diagnostic.FirstAttemptHttpRequestError = exception.HttpRequestError.ToString();
                diagnostic.FirstAttemptHResult = exception.HResult;
                diagnostic.ResponseStatus = null;
                diagnostic.ResponseContentLength = null;
                diagnostic.BrokerResponseConnectionClose = null;
                diagnostic.ResponseBytesRead = 0;
                diagnostic.Stage = "retry_static_asset";
            }
            responseLease.Dispose();

            var retryLease = await ForwardToBrokerAsync(browserRequest, browserUri, cancellationToken, diagnostic);
            try
            {
                var body = await ReadBrokerResponseBodyAsync(retryLease.Response, cancellationToken, diagnostic);
                return new BrokerResponseRead(retryLease, body);
            }
            catch
            {
                retryLease.Dispose();
                throw;
            }
        }
        catch
        {
            responseLease.Dispose();
            throw;
        }
    }

    private static bool IsRetryableStaticAssetResponse(
        CoreWebView2WebResourceRequest browserRequest,
        Uri browserUri,
        HttpIOException exception) =>
        string.Equals(browserRequest.Method, "GET", StringComparison.OrdinalIgnoreCase) &&
        browserUri.AbsolutePath.StartsWith("/commitments/assets/", StringComparison.Ordinal) &&
        exception.HttpRequestError == HttpRequestError.ResponseEnded;

    private async Task<byte[]> ReadBrokerResponseBodyAsync(
        HttpResponseMessage response,
        CancellationToken cancellationToken,
        BridgeRequestDiagnostic? diagnostic)
    {
        if (diagnostic is not null)
        {
            diagnostic.ResponseStatus = (int)response.StatusCode;
            diagnostic.ResponseContentLength = response.Content.Headers.ContentLength;
            diagnostic.BrokerResponseConnectionClose = response.Headers.ConnectionClose;
            diagnostic.Stage = "read_broker_response_body";
        }
        Action<int>? recordResponseBytes = diagnostic is null
            ? null
            : count => diagnostic.ResponseBytesRead += count;
        return await ReadBoundedAsync(
            await response.Content.ReadAsStreamAsync(cancellationToken),
            MaximumResponseBodyBytes,
            cancellationToken,
            recordResponseBytes);
    }

    private async Task<BrokerResponseLease> ForwardToBrokerAsync(
        CoreWebView2WebResourceRequest browserRequest,
        Uri browserUri,
        CancellationToken cancellationToken,
        BridgeRequestDiagnostic? diagnostic = null)
    {
        var localUri = new UriBuilder(Uri.UriSchemeHttp, "127.0.0.1", 8787)
        {
            Path = browserUri.AbsolutePath,
            Query = browserUri.Query.TrimStart('?'),
        }.Uri;
        var request = new HttpRequestMessage(new HttpMethod(browserRequest.Method), localUri)
        {
            Version = HttpVersion.Version11,
            VersionPolicy = HttpVersionPolicy.RequestVersionExact,
        };
        request.Headers.Host = BrokerAddress;
        request.Headers.ConnectionClose = true;

        try
        {
            foreach (var headerName in RequestHeadersFor(browserRequest.Method, browserUri.AbsolutePath))
            {
                if (!browserRequest.Headers.Contains(headerName))
                {
                    continue;
                }

                var value = browserRequest.Headers.GetHeader(headerName);
                if (headerName == "Content-Type")
                {
                    request.Content ??= new ByteArrayContent([]);
                    request.Content.Headers.ContentType = MediaTypeHeaderValue.Parse(value);
                }
                else
                {
                    request.Headers.TryAddWithoutValidation(headerName, value);
                }
            }

            if (browserRequest.Content is not null)
            {
                if (diagnostic is not null) diagnostic.Stage = "read_browser_request_body";
                var bytes = await ReadBoundedAsync(browserRequest.Content, MaximumRequestBodyBytes, cancellationToken);
                if (_ownerAcceptancePhase == "initial" &&
                    string.Equals(browserRequest.Method, "POST", StringComparison.OrdinalIgnoreCase) &&
                    string.Equals(browserUri.AbsolutePath, "/api/v1/owner-verification/synthetic-passport/complete", StringComparison.Ordinal))
                {
                    _syntheticPassportCompletionRequestBody = Encoding.UTF8.GetString(bytes);
                }
                request.Content = new ByteArrayContent(bytes);
                if (browserRequest.Headers.Contains("Content-Type"))
                {
                    request.Content.Headers.ContentType = MediaTypeHeaderValue.Parse(browserRequest.Headers.GetHeader("Content-Type"));
                }
            }

            if (diagnostic is not null) diagnostic.Stage = "send_broker_request";
            var response = await _broker.SendAsync(request, HttpCompletionOption.ResponseHeadersRead, cancellationToken);
            if (diagnostic is not null)
            {
                diagnostic.ResponseStatus = (int)response.StatusCode;
                diagnostic.ResponseContentLength = response.Content.Headers.ContentLength;
                diagnostic.BrokerResponseConnectionClose = response.Headers.ConnectionClose;
                diagnostic.Stage = "read_broker_response_body";
            }
            return new BrokerResponseLease(request, response);
        }
        catch
        {
            request.Dispose();
            throw;
        }
    }

    private static IEnumerable<string> RequestHeadersFor(string method, string path)
    {
        foreach (var headerName in ForwardedRequestHeaders)
        {
            yield return headerName;
        }

        if (!string.Equals(method, "POST", StringComparison.OrdinalIgnoreCase))
        {
            yield break;
        }

        if (ExplicitOwnerStartedPostPaths.Contains(path, StringComparer.Ordinal))
        {
            yield return "X-BHG-Owner-Started";
        }

        if (RecoveryKeyPostPaths.Contains(path, StringComparer.Ordinal) || IsPortableArchiveDeliveryVerificationPath(path))
        {
            yield return "X-BHG-Recovery-Key";
        }

        if (path is "/api/v1/storage/portable-restore/preview" or "/api/v1/storage/legacy-zip/preview" ||
            IsPortableArchiveDeliveryVerificationPath(path))
        {
            yield return "X-BHG-Synthetic-Only";
        }
    }

    private static bool IsPortableArchiveDeliveryVerificationPath(string path)
    {
        const string prefix = "/api/v1/storage/portable-archives/";
        const string suffix = "/verify-delivery";
        if (!path.StartsWith(prefix, StringComparison.Ordinal) || !path.EndsWith(suffix, StringComparison.Ordinal))
        {
            return false;
        }

        var archiveID = path[prefix.Length..^suffix.Length];
        return archiveID.Length == 32 && archiveID.All(Uri.IsHexDigit);
    }

    private sealed class BrokerResponseLease(HttpRequestMessage request, HttpResponseMessage response) : IDisposable
    {
        public HttpResponseMessage Response { get; } = response;

        public void Dispose()
        {
            Response.Dispose();
            request.Dispose();
        }
    }

    private sealed record BrokerResponseRead(BrokerResponseLease Lease, byte[] Body);

    private BridgeRequestDiagnostic? CreateBridgeRequestDiagnostic(CoreWebView2WebResourceRequest request)
    {
        if (_acceptanceReportPath is null)
        {
            return null;
        }

        var path = Uri.TryCreate(request.Uri, UriKind.Absolute, out var uri) ? uri.AbsolutePath : "invalid_uri";
        return new BridgeRequestDiagnostic
        {
            RequestID = Interlocked.Increment(ref _bridgeRequestID),
            StartedUtc = DateTime.UtcNow.ToString("O"),
            Method = request.Method,
            Path = path,
            PipeConnectCountAtStart = Volatile.Read(ref _pipeConnectCount),
            StartedTimestamp = System.Diagnostics.Stopwatch.GetTimestamp(),
        };
    }

    private static void RecordBridgeException(BridgeRequestDiagnostic? diagnostic, Exception exception)
    {
        if (diagnostic is null)
        {
            return;
        }

        diagnostic.ExceptionType = exception.GetType().Name;
        diagnostic.InnerExceptionType = exception.InnerException?.GetType().Name;
        diagnostic.HttpRequestError = exception switch
        {
            HttpIOException httpIOException => httpIOException.HttpRequestError.ToString(),
            HttpRequestException httpRequestException => httpRequestException.HttpRequestError.ToString(),
            _ => null,
        };
        diagnostic.HResult = exception.HResult;
        diagnostic.Stage = diagnostic.Stage + "_failed";
    }

    private void RetainBridgeRequestDiagnostic(BridgeRequestDiagnostic? diagnostic)
    {
        if (diagnostic is null)
        {
            return;
        }

        diagnostic.PipeConnectCountAtEnd = Volatile.Read(ref _pipeConnectCount);
        diagnostic.DurationMilliseconds = System.Diagnostics.Stopwatch.GetElapsedTime(diagnostic.StartedTimestamp).TotalMilliseconds;
        lock (_bridgeDiagnosticsLock)
        {
            if (_bridgeRequestDiagnostics.Count < 128)
            {
                _bridgeRequestDiagnostics.Add(diagnostic);
            }
        }
    }

    private JsonArray BridgeRequestDiagnosticsSnapshot()
    {
        lock (_bridgeDiagnosticsLock)
        {
            return new JsonArray(_bridgeRequestDiagnostics
                .OrderBy(item => item.RequestID)
                .Select(item => (JsonNode?)item.ToJsonObject())
                .ToArray());
        }
    }

    private sealed class BridgeRequestDiagnostic
    {
        public required int RequestID { get; init; }
        public required string StartedUtc { get; init; }
        public required string Method { get; init; }
        public required string Path { get; init; }
        public required int PipeConnectCountAtStart { get; init; }
        public long StartedTimestamp { get; init; }
        public string Stage { get; set; } = "created";
        public int? ResponseStatus { get; set; }
        public long? ResponseContentLength { get; set; }
        public bool? BrokerResponseConnectionClose { get; set; }
        public long ResponseBytesRead { get; set; }
        public int? PipeConnectCountAtEnd { get; set; }
        public double? DurationMilliseconds { get; set; }
        public string? ExceptionType { get; set; }
        public string? InnerExceptionType { get; set; }
        public string? HttpRequestError { get; set; }
        public int? HResult { get; set; }
        public int AssetRetryAttempts { get; set; }
        public string? AssetRetryReason { get; set; }
        public int? FirstAttemptResponseStatus { get; set; }
        public long? FirstAttemptResponseContentLength { get; set; }
        public long? FirstAttemptResponseBytesRead { get; set; }
        public string? FirstAttemptExceptionType { get; set; }
        public string? FirstAttemptHttpRequestError { get; set; }
        public int? FirstAttemptHResult { get; set; }

        public JsonObject ToJsonObject() => new()
        {
            ["request_id"] = RequestID,
            ["started_utc"] = StartedUtc,
            ["method"] = Method,
            ["path"] = Path,
            ["stage"] = Stage,
            ["response_status"] = ResponseStatus,
            ["response_content_length"] = ResponseContentLength,
            ["broker_response_connection_close"] = BrokerResponseConnectionClose,
            ["response_bytes_read"] = ResponseBytesRead,
            ["pipe_connect_count_start"] = PipeConnectCountAtStart,
            ["pipe_connect_count_end"] = PipeConnectCountAtEnd,
            ["duration_ms"] = DurationMilliseconds,
            ["exception_type"] = ExceptionType,
            ["inner_exception_type"] = InnerExceptionType,
            ["http_request_error"] = HttpRequestError,
            ["hresult"] = HResult,
            ["asset_retry_attempts"] = AssetRetryAttempts,
            ["asset_retry_reason"] = AssetRetryReason,
            ["first_attempt_response_status"] = FirstAttemptResponseStatus,
            ["first_attempt_response_content_length"] = FirstAttemptResponseContentLength,
            ["first_attempt_response_bytes_read"] = FirstAttemptResponseBytesRead,
            ["first_attempt_exception_type"] = FirstAttemptExceptionType,
            ["first_attempt_http_request_error"] = FirstAttemptHttpRequestError,
            ["first_attempt_hresult"] = FirstAttemptHResult,
        };
    }

    private async ValueTask<Stream> ConnectBrokerPipeAsync(SocketsHttpConnectionContext _, CancellationToken cancellationToken)
    {
        cancellationToken.ThrowIfCancellationRequested();
        Interlocked.Increment(ref _pipeConnectCount);
        var pipe = new NamedPipeClientStream(
            ".",
            _pipeServerName,
            PipeDirection.InOut,
            PipeOptions.Asynchronous);
        var connectedPipe = await ConnectPipeAsync(pipe, cancellationToken);
#if DEBUG
        if (IsCookieBridgeAcceptance())
        {
            return new AcceptanceRequestLineCaptureStream(connectedPipe, RecordAcceptanceWireRequestLine);
        }
#endif
        return connectedPipe;
    }

    private static bool IsWorkbenchBundlePath(string path) =>
        path.StartsWith("/commitments/assets/index-", StringComparison.Ordinal) &&
        path.EndsWith(".js", StringComparison.Ordinal);

    private void RecordAcceptanceWireRequestLine(string method, string path)
    {
        if (string.Equals(path, "/api/v1/_acceptance/cookie-bridge", StringComparison.Ordinal))
        {
            Volatile.Write(ref _cookieBridgeWireMethod, method);
            Volatile.Write(ref _cookieBridgeWirePath, path);
        }
        else if (IsWorkbenchBundlePath(path))
        {
            Volatile.Write(ref _workbenchBundleWireMethod, method);
            Volatile.Write(ref _workbenchBundleWirePath, path);
        }
    }

    private sealed class AcceptanceRequestLineCaptureStream(Stream inner, Action<string, string> capture) : Stream
    {
        private readonly object _captureLock = new();
        private readonly StringBuilder _method = new(8);
        private readonly StringBuilder _path = new(128);
        private int _lineState;
        private bool _queryStarted;

        public override bool CanRead => inner.CanRead;
        public override bool CanSeek => inner.CanSeek;
        public override bool CanWrite => inner.CanWrite;
        public override bool CanTimeout => inner.CanTimeout;
        public override long Length => inner.Length;
        public override long Position { get => inner.Position; set => inner.Position = value; }
        public override int ReadTimeout { get => inner.ReadTimeout; set => inner.ReadTimeout = value; }
        public override int WriteTimeout { get => inner.WriteTimeout; set => inner.WriteTimeout = value; }

        public override void Flush() => inner.Flush();
        public override Task FlushAsync(CancellationToken cancellationToken) => inner.FlushAsync(cancellationToken);
        public override int Read(byte[] buffer, int offset, int count) => inner.Read(buffer, offset, count);
        public override int Read(Span<byte> buffer) => inner.Read(buffer);
        public override ValueTask<int> ReadAsync(Memory<byte> buffer, CancellationToken cancellationToken = default) => inner.ReadAsync(buffer, cancellationToken);
        public override Task<int> ReadAsync(byte[] buffer, int offset, int count, CancellationToken cancellationToken) => inner.ReadAsync(buffer, offset, count, cancellationToken);
        public override long Seek(long offset, SeekOrigin origin) => inner.Seek(offset, origin);
        public override void SetLength(long value) => inner.SetLength(value);

        public override void Write(byte[] buffer, int offset, int count)
        {
            inner.Write(buffer, offset, count);
            ObserveRequestLines(buffer.AsSpan(offset, count));
        }

        public override void Write(ReadOnlySpan<byte> buffer)
        {
            inner.Write(buffer);
            ObserveRequestLines(buffer);
        }

        public override async Task WriteAsync(byte[] buffer, int offset, int count, CancellationToken cancellationToken)
        {
            await inner.WriteAsync(buffer, offset, count, cancellationToken).ConfigureAwait(false);
            ObserveRequestLines(buffer.AsSpan(offset, count));
        }

        public override async ValueTask WriteAsync(ReadOnlyMemory<byte> buffer, CancellationToken cancellationToken = default)
        {
            await inner.WriteAsync(buffer, cancellationToken).ConfigureAwait(false);
            ObserveRequestLines(buffer.Span);
        }

        public override void WriteByte(byte value)
        {
            Span<byte> singleByte = stackalloc byte[1] { value };
            inner.WriteByte(value);
            ObserveRequestLines(singleByte);
        }

        protected override void Dispose(bool disposing)
        {
            if (disposing)
            {
                inner.Dispose();
            }
            base.Dispose(disposing);
        }

        public override async ValueTask DisposeAsync()
        {
            await inner.DisposeAsync();
            GC.SuppressFinalize(this);
        }

        private void ObserveRequestLines(ReadOnlySpan<byte> bytes)
        {
            List<(string Method, string Path)> completed = [];
            lock (_captureLock)
            {
                foreach (var value in bytes)
                {
                    if (_lineState == 0)
                    {
                        if (value == (byte)' ')
                        {
                            _lineState = 1;
                        }
                        else if (_method.Length < 16 && value is >= 0x21 and <= 0x7e)
                        {
                            _method.Append((char)value);
                        }
                        else
                        {
                            ResetRequestLine();
                        }
                        continue;
                    }

                    if (_lineState == 1)
                    {
                        if (value == (byte)' ')
                        {
                            _lineState = 2;
                        }
                        else if (value == (byte)'?')
                        {
                            _queryStarted = true;
                        }
                        else if (!_queryStarted && _path.Length < 2048 && value is >= 0x21 and <= 0x7e)
                        {
                            _path.Append((char)value);
                        }
                        else if (value is < 0x21 or > 0x7e)
                        {
                            ResetRequestLine();
                        }
                        continue;
                    }

                    if (value == (byte)'\n')
                    {
                        if (_method.Length > 0 && _path.Length > 0)
                        {
                            completed.Add((_method.ToString(), _path.ToString()));
                        }
                        ResetRequestLine();
                    }
                }
            }

            foreach (var (method, path) in completed)
            {
                capture(method, path);
            }
        }

        private void ResetRequestLine()
        {
            _method.Clear();
            _path.Clear();
            _lineState = 0;
            _queryStarted = false;
        }
    }

    private static async ValueTask<Stream> ConnectPipeAsync(NamedPipeClientStream pipe, CancellationToken cancellationToken)
    {
        try
        {
            await pipe.ConnectAsync(5000, cancellationToken);
            return pipe;
        }
        catch
        {
            await pipe.DisposeAsync();
            throw;
        }
    }

    private string BuildResponseHeaders(HttpResponseMessage response, int bodyLength)
    {
        var headers = new StringBuilder()
            .Append("Content-Length: ").Append(bodyLength).Append("\r\n")
            .Append("Cache-Control: no-store\r\n")
            .Append("X-Content-Type-Options: nosniff\r\n");

        if (response.Content.Headers.ContentType is not null)
        {
            headers.Append("Content-Type: ").Append(response.Content.Headers.ContentType).Append("\r\n");
        }

        foreach (var name in ForwardedResponseHeaders)
        {
            if (response.Headers.TryGetValues(name, out var values) || response.Content.Headers.TryGetValues(name, out values))
            {
                foreach (var value in values)
                {
                    if (value.Contains('\r') || value.Contains('\n'))
                    {
                        continue;
                    }
                    headers.Append(name).Append(": ").Append(value).Append("\r\n");
                }
            }
        }

        return headers.ToString();
    }

    private CoreWebView2WebResourceResponse CreateResponse(string body, HttpStatusCode status, string contentType)
    {
        var bytes = Encoding.UTF8.GetBytes(body);
        return _webEnvironment!.CreateWebResourceResponse(
            new MemoryStream(bytes, writable: false),
            (int)status,
            status.ToString(),
            $"Content-Type: {contentType}\r\nContent-Length: {bytes.Length}\r\nCache-Control: no-store\r\nX-Content-Type-Options: nosniff\r\n");
    }

    private static async Task<byte[]> ReadBoundedAsync(
        Stream stream,
        int maximumBytes,
        CancellationToken cancellationToken,
        Action<int>? bytesReadObserver = null)
    {
        using var content = new MemoryStream();
        var buffer = new byte[64 * 1024];
        while (true)
        {
            var read = await stream.ReadAsync(buffer, cancellationToken);
            if (read == 0)
            {
                return content.ToArray();
            }

            if (content.Length + read > maximumBytes)
            {
                throw new InvalidDataException("The local BHG request or response exceeds its size limit.");
            }
            bytesReadObserver?.Invoke(read);
            await content.WriteAsync(buffer.AsMemory(0, read), cancellationToken);
        }
    }

    private void OnNavigationStarting(object? sender, CoreWebView2NavigationStartingEventArgs eventArgs)
    {
        if (Uri.TryCreate(eventArgs.Uri, UriKind.Absolute, out var uri) &&
            string.Equals(uri.Scheme, Uri.UriSchemeHttp, StringComparison.OrdinalIgnoreCase) &&
            string.Equals(uri.Host, "localhost", StringComparison.OrdinalIgnoreCase) &&
            uri.UserInfo.Length == 0 && uri.Port == 8787)
        {
            return;
        }

        eventArgs.Cancel = true;
        SetStatus("External navigation is blocked in this BHG session.");
    }

    private void OnNewWindowRequested(object? sender, CoreWebView2NewWindowRequestedEventArgs eventArgs)
    {
        eventArgs.Handled = true;
        SetStatus("A new window request was blocked. External account flows are not enabled in this build.");
    }

    private static void OnPermissionRequested(object? sender, CoreWebView2PermissionRequestedEventArgs eventArgs)
    {
        eventArgs.State = CoreWebView2PermissionState.Deny;
        eventArgs.Handled = true;
    }

    private void OnWebViewProcessFailed(object? sender, CoreWebView2ProcessFailedEventArgs eventArgs)
    {
        SetStatus("The BHG UI process stopped. Close and reopen the installed app to recover.");
    }

    private async void OnNavigationCompleted(object? sender, CoreWebView2NavigationCompletedEventArgs eventArgs)
    {
        if (_acceptanceReportPath is null || (_acceptanceReportStarted && _passportAcceptancePhase is null))
        {
            return;
        }

        _acceptanceReportStarted = true;
        if (!eventArgs.IsSuccess)
        {
            var report = new JsonObject
            {
                ["error"] = "packaged UI navigation failed",
                ["failureStage"] = "navigation",
                ["failureError"] = eventArgs.WebErrorStatus.ToString(),
                ["apiRequests"] = new JsonArray(),
            };
            await FinishAcceptanceReportAsync(report.ToJsonString());
            return;
        }

        if (_passportAcceptancePhase is not null)
        {
            try
            {
                await StartPassportAcceptanceObserverAsync();
            }
            catch (Exception exception)
            {
                var report = new JsonObject
                {
                    ["status"] = "blocked",
                    ["phase"] = _passportAcceptancePhase,
                    ["run_id"] = _passportAcceptanceRunID,
                    ["reason"] = "passport_acceptance_observer_setup_failed",
                    ["harness_virtual_authenticator_added"] = false,
                    ["harness_performed_writes"] = false,
                    ["error_type"] = exception.GetType().Name,
                };
                await FinishAcceptanceReportAsync(report.ToJsonString());
            }
            return;
        }

        var acceptanceStage = "acceptance_preflight";
        try
        {
            if (_ownerAcceptancePhase == "initial")
            {
#if DEBUG
                acceptanceStage = "rendered_owner_enrollment_action_and_result";
                _ownerJourneyEvidence = await RunSyntheticOwnerJourneyAsync();
#else
                throw new InvalidOperationException("The synthetic owner workflow is available only in a Debug acceptance host.");
#endif
            }
            else if (_ownerAcceptancePhase == "recovery")
            {
#if DEBUG
                acceptanceStage = "post_restart_exact_action_replay_and_state_recovery";
                await WaitForScriptConditionAsync(
                    "document.querySelector('.wb-owner-verification')?.innerText.includes('Owner credential: enrolled') === true",
                    "recovered_enrolled_owner_state",
                    TimeSpan.FromSeconds(20));
                _ownerReplayEvidence = await ReplaySyntheticPassportSaveAsync();
#else
                throw new InvalidOperationException("The synthetic owner workflow is available only in a Debug acceptance host.");
#endif
            }

#if DEBUG
            if (IsCookieBridgeAcceptance())
            {
                acceptanceStage = "cookie_bridge_round_trip";
                _cookieBridgeEvidence = await RunCookieBridgeProbeAsync();
            }
#endif

            acceptanceStage = "rendered_owner_panel_and_service_state";
            const string script = """
                (async()=>{
                  let stage = 'wait_for_shell';
                  const apiRequests = [];
                  const request = async (path, init = {}) => {
                    stage = path;
                    const started = performance.now();
                    let response;
                    try {
                      const method = init.method ?? 'GET';
                      response = await fetch(path, { ...init, cache: 'no-store' });
                      apiRequests.push({ method, path, status: response.status, durationMs: Math.round(performance.now() - started) });
                      return response;
                    } catch (error) {
                      apiRequests.push({ method: init.method ?? 'GET', path, status: null, durationMs: Math.round(performance.now() - started), error: String(error).slice(0, 256) });
                      throw error;
                    }
                  };
                  try {
                    await new Promise(resolve => setTimeout(resolve, 250));
                    const security = await request('/api/v1/security-boundary');
                    stage = '/api/v1/security-boundary:body';
                    const boundary = await security.json();
                    const ownerVerification = await request('/api/v1/owner-verification/status');
                    stage = '/api/v1/owner-verification/status:body';
                    const ownerStatus = await ownerVerification.json();
                    const enrollment = !ownerStatus.available || !ownerStatus.enrolled
                      ? await request('/api/v1/owner-verification/enrollment/options', { method: 'POST' })
                      : null;
                    stage = '/api/v1/owner-verification/enrollment/options:body';
                    const enrollmentBody = enrollment ? await enrollment.json() : {};
                    await new Promise(resolve => setTimeout(resolve, 9000));
                    const workbench = await request('/api/v1/workbench');
                    stage = '/api/v1/workbench:body';
                    const workbenchBody = (await workbench.text()).slice(0, 512);
                    const ownerPanel = document.querySelector('.wb-owner-verification');
                    const ownerPanelBounds = ownerPanel?.getBoundingClientRect();
                    const ownerPanelStyle = ownerPanel ? getComputedStyle(ownerPanel) : null;
                    const ownerPanelRendered = !!ownerPanelBounds && ownerPanelBounds.width > 0 && ownerPanelBounds.height > 0 &&
                      !!ownerPanelStyle && ownerPanelStyle.display !== 'none' && ownerPanelStyle.visibility !== 'hidden';
                    const ownerPanelText = (ownerPanel?.innerText ?? '').slice(0, 2048);
                    const ownerPanelTitle = ownerPanel?.querySelector('h3')?.innerText?.trim() ?? '';
                    const ownerPanelEnrollmentReady = ownerStatus.available === true && ownerStatus.enrolled === false &&
                      enrollment?.status === 200 && enrollmentBody.options?.publicKey?.authenticatorSelection?.userVerification === 'required' &&
                      ownerPanelText.includes('Set up Windows Hello or a security key');
                    const passportSaved = !!ownerStatus.synthetic_passport_item;
                    const passportItem = passportSaved ? ownerStatus.synthetic_passport_item : null;
                    const passportCitation = passportItem?.citation ?? null;
                    const savedAt = Date.parse(passportItem?.saved_at ?? '');
                    const serviceStartedAt = Date.parse(ownerStatus.service_started_at ?? '');
                    const passportRecoveryLabel = !passportSaved
                      ? 'not saved'
                      : Number.isFinite(savedAt) && Number.isFinite(serviceStartedAt) && savedAt < serviceStartedAt
                        ? 'recovered after service restart'
                        : 'saved; restart recovery not verified';
                    const passportRecoveryTitle = passportRecoveryLabel === 'recovered after service restart'
                      ? 'Recovered synthetic Passport item'
                      : 'Saved synthetic Passport item';
                    const passportCitationLabel = passportCitation
                      ? `${passportCitation.section_label}, bytes ${passportCitation.start_byte}–${passportCitation.end_byte}`
                      : '';
                    const ownerPanelStatusMatchesService = ownerPanelRendered && ownerPanelTitle === 'Owner verification and recovery' &&
                      (ownerStatus.available === true
                        ? ownerPanelText.includes(`Owner credential: ${ownerStatus.enrolled ? 'enrolled' : 'not enrolled'}`) &&
                          ownerPanelText.includes(`synthetic Passport item: ${passportRecoveryLabel}`) &&
                          (ownerStatus.enrolled ? !ownerPanelText.includes('Set up Windows Hello or a security key') : ownerPanelEnrollmentReady) &&
                          (!passportSaved || (ownerPanelText.includes(passportRecoveryTitle) &&
                            ownerPanelText.includes(passportItem.item_id) &&
                            ownerPanelText.includes(passportItem.title) &&
                            ownerPanelText.includes(passportItem.text) &&
                            ownerPanelText.includes(passportItem.source_ref) &&
                            ownerPanelText.includes(passportItem.source_sha256) &&
                            ownerPanelText.includes(passportCitation.section_label) &&
                            ownerPanelText.includes(passportCitationLabel) &&
                            ownerPanelText.includes(passportCitation.quote) &&
                            ownerPanelText.includes(passportCitation.quote_sha256)))
                        : ownerPanelText.includes('This development runtime stays locked.') &&
                          !ownerPanelText.includes('Set up Windows Hello or a security key'));
                    if (!ownerPanelStatusMatchesService) {
                      throw new Error('rendered owner panel does not match the live owner-verification service state');
                    }
                    const health = await request('/healthz');
                    stage = '/healthz:body';
                    const healthBody = await health.json();
                    const logo = document.querySelector('.bhg-brand-symbol img');
                    const brandMark = document.querySelector('.bhg-brand-symbol svg');
                    const page = document.querySelector('.bhg-page, .wb-page');
                    chrome.webview.postMessage(JSON.stringify({
                      origin: location.origin,
                      path: location.pathname,
                      view: new URLSearchParams(location.search).get('view') ?? 'seasonal',
                      title: document.title,
                      uiRoot: !!document.querySelector('#root'),
                      logoLoaded: !!brandMark || (!!logo && logo.complete && logo.naturalWidth > 0),
                      logoSrc: logo?.src ?? (brandMark ? 'inline-bhg-mark-svg' : ''),
                      theme: page?.getAttribute('data-theme') ?? (page?.classList.contains('wb-page') ? 'workbench' : ''),
                      securityStatus: security.status,
                      ownerVerificationStatus: ownerVerification.status,
                      ownerVerificationAvailable: ownerStatus.available,
                      ownerCredentialEnrolled: ownerStatus.enrolled,
                      ownerSyntheticActionCompleted: ownerStatus.synthetic_action_completed,
                      ownerSyntheticAction: ownerStatus.synthetic_action ?? null,
                      ownerSyntheticPassportItem: ownerStatus.synthetic_passport_item ?? null,
                      ownerEnrollmentOptionsStatus: enrollment?.status ?? null,
                      ownerEnrollmentUserVerification: enrollmentBody.options?.publicKey?.authenticatorSelection?.userVerification ?? '',
                      ownerPanelRendered,
                      ownerPanelTitle,
                      ownerPanelText,
                      ownerPanelEnrollmentReady,
                      ownerPanelStatusMatchesService,
                      runtimeMode: boundary.runtime_mode,
                      sensitiveAvailable: boundary.sensitive_authorization_available,
                      workbenchStatus: workbench.status,
                      workbenchBody,
                      healthStatus: health.status,
                      executionLedger: healthBody.execution_ledger,
                      providerDispatch: healthBody.provider_dispatch,
                      buildRevision: healthBody.build_revision,
                      apiRequests,
                      webAuthnAvailable: !!(navigator.credentials && navigator.credentials.get && navigator.credentials.create)
                    }));
                  } catch (error) {
                    chrome.webview.postMessage(JSON.stringify({ error: 'packaged UI bridge request failed', failureStage: stage, failureError: String(error).slice(0, 256), apiRequests }));
                  }
                })()
                """;
            await _webView.CoreWebView2.ExecuteScriptAsync(script);
        }
        catch (Exception exception)
        {
            var report = new JsonObject
            {
                ["error"] = "packaged UI acceptance script failed",
                ["failureStage"] = acceptanceStage,
                ["failureError"] = $"{exception.GetType().Name}/0x{exception.HResult:x8}",
                ["failureMessage"] = exception.Message[..Math.Min(exception.Message.Length, 512)],
                ["physicalOwnerPresence"] = false,
                ["apiRequests"] = new JsonArray(),
                ["bridgeFailure"] = _lastBridgeFailure,
                ["bridgeRequest"] = _lastBridgeRequest,
                ["bridgeRequestDiagnostics"] = BridgeRequestDiagnosticsSnapshot(),
                ["cookieBridgeBrowserMethod"] = _cookieBridgeBrowserMethod,
                ["cookieBridgeBrowserPath"] = _cookieBridgeBrowserPath,
                ["cookieBridgeWireMethod"] = Volatile.Read(ref _cookieBridgeWireMethod),
                ["cookieBridgeWirePath"] = Volatile.Read(ref _cookieBridgeWirePath),
                ["workbenchBundleBrowserMethod"] = _workbenchBundleBrowserMethod,
                ["workbenchBundleBrowserPath"] = _workbenchBundleBrowserPath,
                ["workbenchBundleWireMethod"] = Volatile.Read(ref _workbenchBundleWireMethod),
                ["workbenchBundleWirePath"] = Volatile.Read(ref _workbenchBundleWirePath),
                ["brokerConnectionClose"] = _lastBrokerConnectionClose,
                ["pipeConnectCount"] = Volatile.Read(ref _pipeConnectCount),
            };
#if DEBUG
            if (_ownerJourneyFailureDiagnostics is not null)
            {
                report["ownerJourneyFailureDiagnostics"] = _ownerJourneyFailureDiagnostics.DeepClone();
            }
#endif
            if (_cookieBridgeEvidence is not null)
            {
                report["cookieBridge"] = _cookieBridgeEvidence.DeepClone();
            }
            if (_ownerJourneyEvidence is not null)
            {
                report["ownerJourney"] = _ownerJourneyEvidence.DeepClone();
            }
            if (_ownerReplayEvidence is not null)
            {
                report["ownerReplay"] = _ownerReplayEvidence.DeepClone();
            }
            await FinishAcceptanceReportAsync(report.ToJsonString());
        }
    }

    private async void OnWebMessageReceived(object? sender, CoreWebView2WebMessageReceivedEventArgs eventArgs)
    {
        if (_acceptanceReportPath is null)
        {
            return;
        }

        try
        {
            var report = eventArgs.TryGetWebMessageAsString();
            var parsed = JsonNode.Parse(report) as JsonObject ?? throw new InvalidDataException("The packaged UI report must be an object.");
            if (_ownerAcceptancePhase == "initial" && parsed["error"] is null)
            {
#if DEBUG
                await RetainOwnerReplayFixtureAsync();
                if (_ownerJourneyEvidence is null)
                {
                    throw new InvalidDataException("The rendered owner journey did not retain its evidence before the report was written.");
                }
                _ownerJourneyEvidence["replay_fixture_retained"] = true;
#endif
            }
            if (_ownerJourneyEvidence is not null)
            {
                parsed["ownerJourney"] = _ownerJourneyEvidence;
                _ownerJourneyEvidence = null;
            }
            if (_ownerReplayEvidence is not null)
            {
                parsed["ownerReplay"] = _ownerReplayEvidence;
                _ownerReplayEvidence = null;
            }
            if (_cookieBridgeEvidence is not null)
            {
                parsed["cookieBridge"] = _cookieBridgeEvidence;
                _cookieBridgeEvidence = null;
            }
            if (_ownerAcceptancePhase is not null)
            {
                parsed["ownerAcceptanceAuthenticator"] = "synthetic WebView2 CDP virtual authenticator";
                parsed["physicalOwnerPresence"] = false;
            }
            parsed["bridgeFailure"] = _lastBridgeFailure;
            parsed["bridgeRequest"] = _lastBridgeRequest;
            parsed["bridgeRequestDiagnostics"] = BridgeRequestDiagnosticsSnapshot();
            parsed["cookieBridgeBrowserMethod"] = _cookieBridgeBrowserMethod;
            parsed["cookieBridgeBrowserPath"] = _cookieBridgeBrowserPath;
            parsed["cookieBridgeWireMethod"] = Volatile.Read(ref _cookieBridgeWireMethod);
            parsed["cookieBridgeWirePath"] = Volatile.Read(ref _cookieBridgeWirePath);
            parsed["workbenchBundleBrowserMethod"] = _workbenchBundleBrowserMethod;
            parsed["workbenchBundleBrowserPath"] = _workbenchBundleBrowserPath;
            parsed["workbenchBundleWireMethod"] = Volatile.Read(ref _workbenchBundleWireMethod);
            parsed["workbenchBundleWirePath"] = Volatile.Read(ref _workbenchBundleWirePath);
            parsed["brokerConnectionClose"] = _lastBrokerConnectionClose;
            parsed["pipeConnectCount"] = Volatile.Read(ref _pipeConnectCount);
            await FinishAcceptanceReportAsync(parsed.ToJsonString());
        }
        catch (Exception exception)
        {
            var message = exception.Message.Replace('\r', ' ').Replace('\n', ' ');
            var report = new JsonObject
            {
                ["error"] = "packaged UI acceptance result was invalid",
                ["failureStage"] = "web_message_received",
                ["failureError"] = $"{exception.GetType().Name}/0x{exception.HResult:x8}",
                ["failureMessage"] = message[..Math.Min(message.Length, 512)],
                ["bridgeRequestDiagnostics"] = BridgeRequestDiagnosticsSnapshot(),
            };
            await FinishAcceptanceReportAsync(report.ToJsonString());
        }
    }

    private async Task FinishAcceptanceReportAsync(string report)
    {
        if (_acceptanceReportPath is null || _closing)
        {
            return;
        }

        try
        {
            var reportDirectory = Path.GetDirectoryName(_acceptanceReportPath);
            if (!string.IsNullOrEmpty(reportDirectory))
            {
                Directory.CreateDirectory(reportDirectory);
            }
            var temporaryPath = $"{_acceptanceReportPath}.{Guid.NewGuid():N}.tmp";
            try
            {
                await File.WriteAllTextAsync(temporaryPath, report, new UTF8Encoding(false), CancellationToken.None);
                File.Move(temporaryPath, _acceptanceReportPath);
            }
            finally
            {
                if (File.Exists(temporaryPath))
                {
                    File.Delete(temporaryPath);
                }
            }
        }
        catch (Exception exception) when (exception is IOException or UnauthorizedAccessException)
        {
            SetStatus($"The packaged UI could not retain acceptance evidence ({exception.GetType().Name}).");
        }
        finally
        {
            Close();
        }
    }

    private void SetStatus(string message)
    {
        if (_closing || IsDisposed || !IsHandleCreated)
        {
            return;
        }

        if (InvokeRequired)
        {
            BeginInvoke(() => SetStatus(message));
            return;
        }

        _status.Text = message;
    }

    private void OnFormClosed(object? sender, FormClosedEventArgs eventArgs)
    {
        _closing = true;
        _lifetime.Cancel();
        _broker.Dispose();
        _lifetime.Dispose();
    }
}
