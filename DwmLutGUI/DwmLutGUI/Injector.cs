using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Runtime.InteropServices;
using System.Security.AccessControl;
using System.Security.Principal;
using System.Text;
using System.Windows.Forms;

namespace DwmLutGUI
{
    internal static class Injector
    {
        public static readonly bool NoDebug;

        private const string HookDllName = "dwm_lut.dll";
        private const string InitializeExport = "DwmLutInitialize";
        private const string ShutdownExport = "DwmLutShutdown";
        private const uint WaitObject0 = 0x00000000;

        private static readonly string DllName;
        private static readonly string InstallPath;
        private static readonly string DllPath;
        private static readonly string LutsPath;
        private static readonly IntPtr LoadLibraryAAddress;
        private static readonly IntPtr FreeLibraryAddress;

        static Injector()
        {
            // The hook DLL used to live in %SystemRoot%\Temp with a NULL DACL,
            // which let any local user replace the code DWM loads as SYSTEM.
            // ProgramData is machine-wide, survives temp cleaners, and gets an
            // explicit DACL below instead of being opened to everyone.
            InstallPath = Path.Combine(
                Environment.GetFolderPath(Environment.SpecialFolder.CommonApplicationData), "colordwm");
            DllName = HookDllName;
            DllPath = Path.Combine(InstallPath, DllName);
            LutsPath = Path.Combine(InstallPath, "luts");

            var kernel32 = GetModuleHandle("kernel32.dll");
            LoadLibraryAAddress = GetProcAddress(kernel32, "LoadLibraryA");
            FreeLibraryAddress = GetProcAddress(kernel32, "FreeLibrary");

            try
            {
                Process.EnterDebugMode();
            }
            catch (Exception)
            {
#if !DEBUG
                MessageBox.Show("Failed to enter debug mode - will not be able to apply LUTs.");
#endif
                NoDebug = true;
            }
        }

        public static bool? GetStatus()
        {
            if (NoDebug) return null;

            var dwmInstances = Process.GetProcessesByName("dwm");
            if (dwmInstances.Length == 0) return null;

            bool? result = false;
            foreach (var dwm in dwmInstances)
            {
                try
                {
                    var modules = dwm.Modules;
                    foreach (ProcessModule module in modules)
                    {
                        if (module.ModuleName == DllName)
                        {
                            result = true;
                        }

                        module.Dispose();
                    }
                }
                catch
                {
                    result = null;
                }

                dwm.Dispose();
            }

            return result;
        }

        private static void CopyOrConvertLut(string source, string dest)
        {
            var extension = source.Split('.').Last().ToLower();
            switch (extension)
            {
                case "cube":
                    File.Copy(source, dest, true);
                    break;
                case "txt":
                {
                    var lines = File.ReadAllLines(source);

                    using (var file = new StreamWriter(dest, false))
                    {
                        file.WriteLine("LUT_3D_SIZE 65");

                        for (var b = 0; b < 65; b++)
                        {
                            for (var g = 0; g < 65; g++)
                            {
                                for (var r = 0; r < 65; r++)
                                {
                                    var line = lines[g + 65 * (r + 65 * b)];
                                    var start = 1;
                                    var found = 0;

                                    while (found != 3)
                                    {
                                        if (line[start++] == ' ') found++;
                                    }

                                    file.WriteLine(line.Substring(start));
                                }
                            }
                        }
                    }

                    break;
                }
                default:
                    throw new Exception("Unsupported LUT format: " + extension);
            }

            SecurePath(dest, false);
        }

        private static void ElevatePrivilege()
        {
            var pid = Process.GetProcessesByName("lsass")[0].Id;
            var processHandle = OpenProcess(DesiredAccess.ProcessQueryLimitedInformation, true, (uint)pid);
            var openProcessResult = OpenProcessToken(processHandle, DesiredAccess.MaximumAllowed, out var impersonatedTokenHandle);
            if (!openProcessResult)
            {
                throw new Exception("Failed to open process token");
            }
            var impersonateResult = ImpersonateLoggedOnUser(impersonatedTokenHandle);
            if (!impersonateResult)
            {
                throw new Exception("Failed to impersonate logged on user");
            }

            using (var identity = System.Security.Principal.WindowsIdentity.GetCurrent())
            {
                if (!identity.IsSystem)
                {
                    throw new Exception("Not running as SYSTEM");
                }
            }
        }

        public static void Inject(IEnumerable<MonitorData> monitors)
        {
            ElevatePrivilege();

            // Everything below runs with an impersonated SYSTEM token. If any step
            // threw, the thread used to stay SYSTEM for the rest of the process
            // lifetime, so the whole body is guarded and the token is reverted in
            // finally no matter how we leave.
            try
            {
                // A previous app run (or 1.0.10 and older) may still have a
                // dwm_lut.dll mapped into DWM. LoadLibrary would return that
                // module instead of the freshly built one, and its exports have
                // different addresses. Unload it first; its DllMain performs the
                // old-style cleanup.
                if (!UnloadAllModules())
                {
                    throw new Exception("Could not unload the previous LUT hook DLL from DWM.");
                }
                RemoveLegacyArtifacts();

                Directory.CreateDirectory(InstallPath);
                SecurePath(InstallPath, true);

                bool copied = false;
                for (int attempt = 0; attempt < 20; attempt++)
                {
                    try
                    {
                        File.Copy(AppDomain.CurrentDomain.BaseDirectory + DllName, DllPath, true);
                        copied = true;
                        break;
                    }
                    catch (IOException)
                    {
                        System.Threading.Thread.Sleep(50);
                    }
                }

                if (!copied)
                {
                    // Fallback to try copying one last time, let it throw the real error if it fails
                    File.Copy(AppDomain.CurrentDomain.BaseDirectory + DllName, DllPath, true);
                }

                SecurePath(DllPath, false);

                if (Directory.Exists(LutsPath))
                {
                    Directory.Delete(LutsPath, true);
                }

                Directory.CreateDirectory(LutsPath);
                SecurePath(LutsPath, true);

                foreach (var monitor in monitors)
                {
                    if (!string.IsNullOrEmpty(monitor.SdrLutPath))
                    {
                        var dest = Path.Combine(LutsPath, monitor.Position.Replace(',', '_') + ".cube");
                        CopyOrConvertLut(monitor.SdrLutPath, dest);
                    }

                    if (string.IsNullOrEmpty(monitor.HdrLutPath)) continue;
                    {
                        var dest = Path.Combine(LutsPath, monitor.Position.Replace(',', '_') + "_hdr.cube");
                        CopyOrConvertLut(monitor.HdrLutPath, dest);
                    }
                }

                var failed = false;
                foreach (var dwm in Process.GetProcessesByName("dwm"))
                {
                    try
                    {
                        var moduleBase = InjectLibrary(dwm, DllPath);
                        if (moduleBase == IntPtr.Zero)
                        {
                            failed = true;
                            continue;
                        }

                        // Initialize outside DllMain on a dedicated thread and
                        // wait for it, so a malformed LUT or a DWM update is a
                        // clean error instead of a hang under the loader lock.
                        if (!CallRemoteExport(dwm, moduleBase, InitializeExport, 30000))
                        {
                            failed = true;
                        }
                    }
                    finally
                    {
                        dwm.Dispose();
                    }
                }

                if (failed)
                {
                    UnloadAllModules();
                    try
                    {
                        File.Delete(DllPath);
                    }
                    catch { }
                    throw new Exception(
                        "Failed to load or initialize the LUT hook DLL. This probably means that a LUT file is malformed or that DWM got updated.");
                }
            }
            finally
            {
                try
                {
                    if (Directory.Exists(LutsPath))
                    {
                        Directory.Delete(LutsPath, true);
                    }
                }
                catch { }

                RevertToSelf();
            }
        }

        public static void Uninject()
        {
            bool elevated = false;
            try
            {
                ElevatePrivilege();
                elevated = true;
            }
            catch { }

            try
            {
                // FreeLibrary runs DllMain(DLL_PROCESS_DETACH), which performs the
                // cleanup. Do not call an export by offset here: the mapped copy
                // may have been built by an older release with different RVAs.
                UnloadAllModules();
                RemoveLegacyArtifacts();
            }
            finally
            {
                try
                {
                    File.Delete(DllPath);
                }
                catch { }

                try
                {
                    if (Directory.Exists(LutsPath))
                    {
                        Directory.Delete(LutsPath, true);
                    }
                }
                catch { }

                if (elevated)
                {
                    RevertToSelf();
                }
            }
        }

        private static bool UnloadAllModules()
        {
            var allGone = true;

            foreach (var dwm in Process.GetProcessesByName("dwm"))
            {
                try
                {
                    // After a compositor crash the dead process can still be
                    // enumerated for a moment; that is not a stuck module.
                    if (dwm.HasExited) continue;

                    var moduleBase = GetRemoteModuleBaseOnce(dwm, DllName);
                    if (moduleBase == IntPtr.Zero) continue;

                    // Stop hooks and release D3D resources on a dedicated
                    // thread before FreeLibrary. DllMain then has nothing left
                    // to do; builds without the export fall back to its detach.
                    CallRemoteExport(dwm, moduleBase, ShutdownExport, 5000);
                    FreeRemote(dwm, moduleBase);

                    // DLL_PROCESS_DETACH runs on the loader thread; give it a
                    // moment before deciding the module is stuck.
                    for (int i = 0; i < 20; i++)
                    {
                        if (dwm.HasExited || GetRemoteModuleBaseOnce(dwm, DllName) == IntPtr.Zero)
                        {
                            break;
                        }

                        System.Threading.Thread.Sleep(50);
                    }

                    if (!dwm.HasExited && GetRemoteModuleBaseOnce(dwm, DllName) != IntPtr.Zero)
                    {
                        allGone = false;
                    }
                }
                catch
                {
                    try
                    {
                        if (!dwm.HasExited) allGone = false;
                    }
                    catch { }
                }
                finally
                {
                    dwm.Dispose();
                }
            }

            return allGone;
        }

        private static IntPtr InjectLibrary(Process dwm, string dllPath)
        {
            var bytes = Encoding.ASCII.GetBytes(dllPath);
            var address = VirtualAllocEx(dwm.Handle, IntPtr.Zero, (UIntPtr)bytes.Length,
                AllocationType.Reserve | AllocationType.Commit, MemoryProtection.ReadWrite);
            if (address == IntPtr.Zero)
            {
                return IntPtr.Zero;
            }

            try
            {
                if (!WriteProcessMemory(dwm.Handle, address, bytes, (UIntPtr)bytes.Length, out _))
                {
                    return IntPtr.Zero;
                }

                var thread = CreateRemoteThread(dwm.Handle, IntPtr.Zero, 0, LoadLibraryAAddress, address, 0, out _);
                if (thread == IntPtr.Zero)
                {
                    return IntPtr.Zero;
                }

                try
                {
                    WaitForSingleObject(thread, 30000);
                    GetExitCodeThread(thread, out var exitCode);
                    if (exitCode == 0)
                    {
                        return IntPtr.Zero;
                    }
                }
                finally
                {
                    CloseHandle(thread);
                }
            }
            finally
            {
                VirtualFreeEx(dwm.Handle, address, 0, FreeType.Release);
            }

            // GetExitCodeThread only returns a DWORD, so the HMODULE from
            // LoadLibrary can be truncated on 64-bit. Ask for the real base.
            return GetRemoteModuleBase(dwm, DllName);
        }

        private static bool CallRemoteExport(Process process, IntPtr moduleBase, string exportName, uint timeoutMs)
        {
            // A malformed or foreign module must never abort the unload path;
            // an absent export simply means there is nothing to call.
            IntPtr address;
            try
            {
                address = GetRemoteExport(process, moduleBase, exportName);
            }
            catch
            {
                return false;
            }

            if (address == IntPtr.Zero) return false;

            var thread = CreateRemoteThread(process.Handle, IntPtr.Zero, 0, address, IntPtr.Zero, 0, out _);
            if (thread == IntPtr.Zero) return false;

            try
            {
                var wait = WaitForSingleObject(thread, timeoutMs);
                GetExitCodeThread(thread, out var result);
                return wait == WaitObject0 && result == 0;
            }
            finally
            {
                CloseHandle(thread);
            }
        }

        private static void FreeRemote(Process process, IntPtr moduleBase)
        {
            var thread = CreateRemoteThread(process.Handle, IntPtr.Zero, 0, FreeLibraryAddress, moduleBase, 0, out _);
            if (thread == IntPtr.Zero) return;

            try
            {
                WaitForSingleObject(thread, 5000);
            }
            finally
            {
                CloseHandle(thread);
            }
        }

        private static IntPtr GetRemoteModuleBaseOnce(Process process, string moduleName)
        {
            try
            {
                foreach (ProcessModule module in process.Modules)
                {
                    try
                    {
                        if (string.Equals(module.ModuleName, moduleName, StringComparison.OrdinalIgnoreCase))
                        {
                            return module.BaseAddress;
                        }
                    }
                    finally
                    {
                        module.Dispose();
                    }
                }
            }
            catch { }

            return IntPtr.Zero;
        }

        private static IntPtr GetRemoteModuleBase(Process process, string moduleName)
        {
            for (int attempt = 0; attempt < 20; attempt++)
            {
                try
                {
                    foreach (ProcessModule module in process.Modules)
                    {
                        try
                        {
                            if (string.Equals(module.ModuleName, moduleName, StringComparison.OrdinalIgnoreCase))
                            {
                                return module.BaseAddress;
                            }
                        }
                        finally
                        {
                            module.Dispose();
                        }
                    }
                }
                catch { }

                System.Threading.Thread.Sleep(50);
            }

            return IntPtr.Zero;
        }

        // Parses the export table of the module that is actually mapped inside
        // DWM. The local file is not authoritative: after an upgrade the mapped
        // copy can be an older build with different RVAs or no export at all.
        private static IntPtr GetRemoteExport(Process process, IntPtr moduleBase, string exportName)
        {
            var dos = new byte[0x40];
            if (!ReadProcessMemory(process.Handle, moduleBase, dos, (UIntPtr)dos.Length, out _)) return IntPtr.Zero;
            if (dos[0] != (byte)'M' || dos[1] != (byte)'Z') return IntPtr.Zero;

            var ntOffset = moduleBase + BitConverter.ToInt32(dos, 0x3C);
            // Enough for the signature, file header and the start of the
            // optional header; the PE magic lives at +0x18, not inside the
            // 0x18-byte signature block.
            var nt = new byte[0x40];
            if (!ReadProcessMemory(process.Handle, ntOffset, nt, (UIntPtr)nt.Length, out _)) return IntPtr.Zero;
            if (nt[0] != (byte)'P' || nt[1] != (byte)'E') return IntPtr.Zero;

            var magic = BitConverter.ToUInt16(nt, 0x18);
            var dataDirectory = magic == 0x20B ? 0x70 : 0x60;
            var exportDirectoryEntry = new byte[8];
            if (!ReadProcessMemory(process.Handle, ntOffset + 0x18 + dataDirectory, exportDirectoryEntry,
                    (UIntPtr)exportDirectoryEntry.Length, out _))
            {
                return IntPtr.Zero;
            }

            var exportRva = BitConverter.ToUInt32(exportDirectoryEntry, 0);
            var exportSize = BitConverter.ToUInt32(exportDirectoryEntry, 4);
            if (exportRva == 0 || exportSize == 0) return IntPtr.Zero;

            var exportDirectory = new byte[40];
            if (!ReadProcessMemory(process.Handle, moduleBase + (int)exportRva, exportDirectory,
                    (UIntPtr)exportDirectory.Length, out _))
            {
                return IntPtr.Zero;
            }

            var numberOfNames = BitConverter.ToUInt32(exportDirectory, 24);
            var addressOfFunctions = BitConverter.ToUInt32(exportDirectory, 28);
            var addressOfNames = BitConverter.ToUInt32(exportDirectory, 32);
            var addressOfNameOrdinals = BitConverter.ToUInt32(exportDirectory, 36);

            for (uint i = 0; i < numberOfNames; i++)
            {
                var nameRvaBytes = new byte[4];
                if (!ReadProcessMemory(process.Handle, moduleBase + (int)addressOfNames + (int)i * 4,
                        nameRvaBytes, (UIntPtr)nameRvaBytes.Length, out _))
                {
                    return IntPtr.Zero;
                }

                var nameRva = BitConverter.ToUInt32(nameRvaBytes, 0);
                var nameAddress = moduleBase + (int)nameRva;
                var untilPageEnd = 4096 - (int)(nameAddress.ToInt64() & 0xFFF);
                var nameBytes = new byte[Math.Min(64, untilPageEnd)];
                if (!ReadProcessMemory(process.Handle, nameAddress, nameBytes,
                        (UIntPtr)nameBytes.Length, out _))
                {
                    continue;
                }

                var nameLength = Array.IndexOf(nameBytes, (byte)0);
                if (nameLength < 0) continue;

                var name = Encoding.ASCII.GetString(nameBytes, 0, nameLength);
                if (!string.Equals(name, exportName, StringComparison.Ordinal)) continue;

                var ordinalBytes = new byte[2];
                if (!ReadProcessMemory(process.Handle, moduleBase + (int)addressOfNameOrdinals + (int)i * 2,
                        ordinalBytes, (UIntPtr)ordinalBytes.Length, out _))
                {
                    return IntPtr.Zero;
                }

                var functionBytes = new byte[4];
                var functionEntry = moduleBase + (int)addressOfFunctions + BitConverter.ToUInt16(ordinalBytes, 0) * 4;
                if (!ReadProcessMemory(process.Handle, functionEntry, functionBytes, (UIntPtr)functionBytes.Length, out _))
                {
                    return IntPtr.Zero;
                }

                var functionRva = BitConverter.ToUInt32(functionBytes, 0);
                if (functionRva == 0) return IntPtr.Zero;

                return moduleBase + (int)functionRva;
            }

            return IntPtr.Zero;
        }

        private static void RemoveLegacyArtifacts()
        {
            // 1.0.9 and older dropped both the DLL and the LUT staging folder in
            // %SystemRoot%\Temp and removed their DACL. Delete those leftovers.
            try
            {
                var legacyDll = Environment.ExpandEnvironmentVariables("%SystemRoot%\\Temp\\" + DllName);
                if (File.Exists(legacyDll))
                {
                    File.Delete(legacyDll);
                }
            }
            catch { }

            try
            {
                var legacyLuts = Environment.ExpandEnvironmentVariables("%SystemRoot%\\Temp\\luts");
                if (Directory.Exists(legacyLuts))
                {
                    Directory.Delete(legacyLuts, true);
                }
            }
            catch { }
        }

        private static void SecurePath(string path, bool directory)
        {
            var system = new SecurityIdentifier(WellKnownSidType.LocalSystemSid, null);
            var administrators = new SecurityIdentifier(WellKnownSidType.BuiltinAdministratorsSid, null);
            var users = new SecurityIdentifier(WellKnownSidType.BuiltinUsersSid, null);
            // DWM-<session> is the account the compositor runs as. It only needs
            // to read the DLL and the LUTs; nothing else may write them.
            var dwm = new SecurityIdentifier("S-1-5-90-" + Process.GetCurrentProcess().SessionId);

            if (directory)
            {
                var security = new DirectorySecurity();
                security.SetAccessRuleProtection(true, false);
                security.AddAccessRule(new FileSystemAccessRule(system, FileSystemRights.FullControl,
                    InheritanceFlags.ContainerInherit | InheritanceFlags.ObjectInherit,
                    PropagationFlags.None, AccessControlType.Allow));
                security.AddAccessRule(new FileSystemAccessRule(administrators, FileSystemRights.FullControl,
                    InheritanceFlags.ContainerInherit | InheritanceFlags.ObjectInherit,
                    PropagationFlags.None, AccessControlType.Allow));
                security.AddAccessRule(new FileSystemAccessRule(users, FileSystemRights.ReadAndExecute,
                    InheritanceFlags.ContainerInherit | InheritanceFlags.ObjectInherit,
                    PropagationFlags.None, AccessControlType.Allow));
                security.AddAccessRule(new FileSystemAccessRule(dwm, FileSystemRights.ReadAndExecute,
                    InheritanceFlags.ContainerInherit | InheritanceFlags.ObjectInherit,
                    PropagationFlags.None, AccessControlType.Allow));
                Directory.SetAccessControl(path, security);
            }
            else
            {
                var security = new FileSecurity();
                security.SetAccessRuleProtection(true, false);
                security.AddAccessRule(new FileSystemAccessRule(system, FileSystemRights.FullControl,
                    AccessControlType.Allow));
                security.AddAccessRule(new FileSystemAccessRule(administrators, FileSystemRights.FullControl,
                    AccessControlType.Allow));
                security.AddAccessRule(new FileSystemAccessRule(users, FileSystemRights.ReadAndExecute,
                    AccessControlType.Allow));
                security.AddAccessRule(new FileSystemAccessRule(dwm, FileSystemRights.ReadAndExecute,
                    AccessControlType.Allow));
                File.SetAccessControl(path, security);
            }
        }

        [DllImport("kernel32.dll")]
        private static extern IntPtr GetModuleHandle(string lpFileName);

        [DllImport("kernel32.dll")]
        private static extern IntPtr GetProcAddress(IntPtr hModule, string procName);

        [DllImport("kernel32.dll", SetLastError = true)]
        private static extern bool FreeLibrary(IntPtr hModule);

        [DllImport("kernel32.dll")]
        private static extern IntPtr VirtualAllocEx(IntPtr hProcess, IntPtr lpAddress, UIntPtr dwSize,
            AllocationType flAllocationType, MemoryProtection flProtect);

        [DllImport("kernel32.dll", SetLastError = true)]
        private static extern bool ReadProcessMemory(IntPtr hProcess, IntPtr lpBaseAddress, byte[] lpBuffer,
            UIntPtr nSize, out UIntPtr lpNumberOfBytesRead);

        [DllImport("kernel32.dll", SetLastError = true)]
        private static extern bool WriteProcessMemory(IntPtr hProcess, IntPtr lpBaseAddress, byte[] lpBuffer,
            UIntPtr nSize, out UIntPtr lpNumberOfBytesWritten);

        [DllImport("kernel32.dll")]
        private static extern bool VirtualFreeEx(IntPtr hProcess, IntPtr lpAddress, int dwSize, FreeType dwFreeType);

        [DllImport("kernel32.dll", SetLastError = true)]
        private static extern IntPtr CreateRemoteThread(IntPtr hProcess, IntPtr lpThreadAttributes, uint dwStackSize,
            IntPtr lpStartAddress, IntPtr lpParameter, uint dwCreationFlags, out uint lpThreadId);

        [DllImport("kernel32.dll")]
        private static extern uint WaitForSingleObject(IntPtr hHandle, uint dwMilliseconds);

        [DllImport("kernel32.dll")]
        private static extern bool GetExitCodeThread(IntPtr hThread, out uint lpExitCode);

        [DllImport("kernel32.dll")]
        private static extern IntPtr CloseHandle(IntPtr hObject);

        [DllImport("kernel32.dll")]
        private static extern IntPtr OpenProcess(DesiredAccess dwDesiredAccess, bool bInheritHandle,
                       uint dwProcessId);

        [DllImport("advapi32.dll", SetLastError = true)]
        private static extern bool OpenProcessToken(IntPtr processHandle, DesiredAccess desiredAccess, out IntPtr tokenHandle);

        [DllImport("advapi32.dll", SetLastError = true)]
        private static extern bool ImpersonateLoggedOnUser(IntPtr hToken);

        [DllImport("advapi32.dll", SetLastError = true)]
        private static extern bool RevertToSelf();

        [Flags]
        private enum FreeType
        {
            Release = 0x8000,
        }

        [Flags]
        private enum AllocationType
        {
            Commit = 0x1000,
            Reserve = 0x2000
        }

        [Flags]
        private enum MemoryProtection
        {
            ReadWrite = 0x04
        }

        [Flags]
        private enum DesiredAccess
        {
            ProcessQueryLimitedInformation = 0x1000,
            MaximumAllowed = 0x02000000
        }
    }
}
