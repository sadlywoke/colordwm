using System;
using System.IO;
using System.Net;
using System.Net.Http;
using System.Reflection;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using System.Windows.Forms;
using System.Windows.Threading;
using Microsoft.Win32;

namespace DwmLutGUI
{
    /// <summary>
    /// Anonymous usage counter. Sends a random install id, the app version and the
    /// Windows build once per launch and once a day while running, so the author can
    /// see how many people installed colordwm and how many still use it.
    ///
    /// Asked once on first run with a plain Windows dialog. Can be switched off any
    /// time from the tray menu or with COLORDWM_NO_ANALYTICS=1.
    /// </summary>
    internal static class Analytics
    {
        private const string Endpoint = "https://analytics.bblab.lol/v1/ping";
        private const string ConsentFileName = "analytics.cfg";
        private const string IdFileName = "install.id";

        private static readonly HttpClient Client = new HttpClient
        {
            Timeout = TimeSpan.FromSeconds(5)
        };

        private static string _installId;
        private static DispatcherTimer _timer;
        private static bool _running;
        private static bool _promptedThisRun;

        /// <summary>Set by COLORDWM_NO_ANALYTICS=1, which wins over everything.</summary>
        public static bool DisabledByEnvironment
        {
            get
            {
                var value = Environment.GetEnvironmentVariable("COLORDWM_NO_ANALYTICS");
                if (string.IsNullOrEmpty(value)) return false;
                value = value.Trim();
                return value == "1" || value.Equals("true", StringComparison.OrdinalIgnoreCase);
            }
        }

        public static bool IsEnabled
        {
            get { return !DisabledByEnvironment && LoadConsent() == true; }
        }

        /// <summary>
        /// Called once from the main window. Asks for consent on first run (unless the
        /// app was started silently by autostart), then starts reporting if allowed.
        /// </summary>
        public static void Start()
        {
            if (DisabledByEnvironment) return;

            var consent = LoadConsent();

            if (consent == null)
            {
                // Do not pop a dialog at logon or in a background -apply run. The next
                // time the user actually opens the window, the question gets asked.
                if (IsSilentLaunch()) return;
                if (_promptedThisRun) return;
                _promptedThisRun = true;

                consent = AskConsent();
                SaveConsent(consent.Value);
            }

            if (consent == true) Begin();
        }

        private static bool AskConsent()
        {
            var result = MessageBox.Show(
                "Help keep colordwm alive?\n\n" +
                "It counts how many people use it and how many are active. Once at startup " +
                "and once a day while it runs, it sends a random ID, the app version and your " +
                "Windows build.\n\n" +
                "Nothing personal is in there: no name, no hardware, no monitor setup, no LUT " +
                "files, no IP addresses.\n\n" +
                "You can change this any time in the tray menu.",
                "colordwm",
                MessageBoxButtons.YesNo,
                MessageBoxIcon.Question);

            return result == DialogResult.Yes;
        }

        /// <summary>Used by the tray menu toggle.</summary>
        public static void SetEnabled(bool enabled)
        {
            if (DisabledByEnvironment) return;

            SaveConsent(enabled);
            if (enabled)
            {
                Begin();
            }
            else
            {
                Stop();
            }
        }

        private static void Begin()
        {
            if (_running) return;

            try
            {
                _installId = LoadOrCreateInstallId();
            }
            catch
            {
                return; // no writable location, stay quiet
            }

            if (string.IsNullOrEmpty(_installId)) return;

            _running = true;

            // Fire and forget: the UI is never waiting on this.
            Task.Run(() => Send("launch"));

            _timer = new DispatcherTimer { Interval = TimeSpan.FromHours(24) };
            _timer.Tick += delegate { Task.Run(() => Send("heartbeat")); };
            _timer.Start();
        }

        private static void Stop()
        {
            if (_timer != null)
            {
                _timer.Stop();
                _timer = null;
            }
            _running = false;
            _installId = null;
        }

        private static bool IsSilentLaunch()
        {
            var args = Environment.GetCommandLineArgs();
            for (int i = 1; i < args.Length; i++)
            {
                var arg = args[i].Trim().ToLowerInvariant();
                if (arg == "-apply" || arg == "-minimize" || arg == "-exit") return true;
            }
            return false;
        }

        // ---- consent file ----

        private static bool? LoadConsent()
        {
            foreach (var path in ConsentCandidates())
            {
                try
                {
                    if (!File.Exists(path)) continue;
                    var text = File.ReadAllText(path).Trim();
                    if (text.Equals("on", StringComparison.OrdinalIgnoreCase)) return true;
                    if (text.Equals("off", StringComparison.OrdinalIgnoreCase)) return false;
                }
                catch
                {
                    // try the next location
                }
            }
            return null;
        }

        private static void SaveConsent(bool enabled)
        {
            foreach (var path in ConsentCandidates())
            {
                try
                {
                    var dir = Path.GetDirectoryName(path);
                    if (!string.IsNullOrEmpty(dir)) Directory.CreateDirectory(dir);
                    File.WriteAllText(path, enabled ? "on" : "off");
                    return;
                }
                catch
                {
                    // try the next location
                }
            }
        }

        private static string[] ConsentCandidates()
        {
            return new[]
            {
                Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.CommonApplicationData), "colordwm", ConsentFileName),
                Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "colordwm", ConsentFileName)
            };
        }

        // ---- install id ----

        private static string LoadOrCreateInstallId()
        {
            foreach (var dir in CandidateDirs())
            {
                try
                {
                    Directory.CreateDirectory(dir);
                    var path = Path.Combine(dir, IdFileName);
                    if (File.Exists(path))
                    {
                        var existing = File.ReadAllText(path).Trim();
                        if (IsValidId(existing)) return existing;
                    }

                    var id = Guid.NewGuid().ToString("D");
                    File.WriteAllText(path, id);
                    return id;
                }
                catch
                {
                    // try the next location
                }
            }
            return null;
        }

        private static string[] CandidateDirs()
        {
            return new[]
            {
                Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.CommonApplicationData), "colordwm"),
                Path.Combine(Environment.GetFolderPath(Environment.SpecialFolder.LocalApplicationData), "colordwm")
            };
        }

        private static bool IsValidId(string id)
        {
            if (string.IsNullOrEmpty(id) || id.Length < 8 || id.Length > 64) return false;
            foreach (var c in id)
            {
                var ok = (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F') || c == '-';
                if (!ok) return false;
            }
            return true;
        }

        // ---- sender ----

        private static void Send(string evt)
        {
            try
            {
                ServicePointManager.SecurityProtocol |= SecurityProtocolType.Tls12;

                var payload = new StringBuilder(160);
                payload.Append("{\"id\":\"").Append(_installId).Append('"');
                payload.Append(",\"e\":\"").Append(evt).Append('"');
                payload.Append(",\"v\":\"").Append(AppVersion()).Append('"');
                payload.Append(",\"o\":\"").Append(OsBuild()).Append('"');
                payload.Append(",\"a\":\"x64\"}");

                using (var content = new StringContent(payload.ToString(), Encoding.UTF8, "application/json"))
                using (var response = Client.PostAsync(Endpoint, content).GetAwaiter().GetResult())
                {
                    // Any status is fine; a failure just means one less data point.
                }
            }
            catch
            {
                // Never surface analytics errors to the user.
            }
        }

        private static string AppVersion()
        {
            try
            {
                var version = Assembly.GetExecutingAssembly().GetName().Version;
                return version.Major + "." + version.Minor + "." + version.Build;
            }
            catch
            {
                return "unknown";
            }
        }

        private static string OsBuild()
        {
            try
            {
                using (var key = Registry.LocalMachine.OpenSubKey(@"SOFTWARE\Microsoft\Windows NT\CurrentVersion"))
                {
                    var build = key?.GetValue("CurrentBuildNumber") as string;
                    if (!string.IsNullOrEmpty(build)) return build.Trim();
                }
            }
            catch
            {
                // fall through
            }

            try
            {
                return Environment.OSVersion.Version.Build.ToString();
            }
            catch
            {
                return "unknown";
            }
        }
    }
}
