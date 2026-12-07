using System;
using System.IO;
using System.Net;
using System.Net.Http;
using System.Reflection;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using System.Windows.Threading;
using Microsoft.Win32;

namespace DwmLutGUI
{
    /// <summary>
    /// Anonymous usage counter. Sends a random install id, the app version and the
    /// Windows build once per launch and once a day while running, so the author can
    /// see how many people installed colordwm and how many still use it.
    ///
    /// Nothing else is collected: no hardware id, no username, no monitor setup, no
    /// LUT paths. Set COLORDWM_NO_ANALYTICS=1 to turn it off.
    /// </summary>
    internal static class Analytics
    {
        private const string Endpoint = "https://79-108-164-168.sslip.io/v1/ping";

        private static readonly HttpClient Client = new HttpClient
        {
            Timeout = TimeSpan.FromSeconds(5)
        };

        private static string _installId;
        private static DispatcherTimer _timer;
        private static int _started;

        public static void Start()
        {
            if (Interlocked.Exchange(ref _started, 1) == 1) return;
            if (IsOptedOut()) return;

            try
            {
                _installId = LoadOrCreateInstallId();
            }
            catch
            {
                return; // no writable location, stay quiet
            }

            if (string.IsNullOrEmpty(_installId)) return;

            // Fire and forget: the UI is never waiting on this.
            Task.Run(() => Send("launch"));

            _timer = new DispatcherTimer { Interval = TimeSpan.FromHours(24) };
            _timer.Tick += delegate { Task.Run(() => Send("heartbeat")); };
            _timer.Start();
        }

        private static bool IsOptedOut()
        {
            var value = Environment.GetEnvironmentVariable("COLORDWM_NO_ANALYTICS");
            if (string.IsNullOrEmpty(value)) return false;
            value = value.Trim();
            return value == "1" || value.Equals("true", StringComparison.OrdinalIgnoreCase);
        }

        private static string LoadOrCreateInstallId()
        {
            foreach (var dir in CandidateDirs())
            {
                try
                {
                    Directory.CreateDirectory(dir);
                    var path = Path.Combine(dir, "install.id");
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
