using System.Text.RegularExpressions;
using System.IO.Pipes;
using System.Windows.Forms;

namespace BHG.AppHost;

internal static class Program
{
    private static readonly Regex PipeNamePattern = new(
        @"^\\\\\.\\pipe\\BHG-[0-9a-f]{32}$",
        RegexOptions.IgnoreCase | RegexOptions.CultureInvariant | RegexOptions.Compiled);

    [STAThread]
    private static int Main(string[] args)
    {
        ApplicationConfiguration.Initialize();
        if (args.Length == 0 || !PipeNamePattern.IsMatch(args[0]))
        {
            MessageBox.Show(
                "BHG must be opened by its local broker. Close this window and start BHG from its installed app entry.",
                "BHG could not connect",
                MessageBoxButtons.OK,
                MessageBoxIcon.Warning);
            return 2;
        }

#if DEBUG
        if (args.Length == 4 && args[1] == "--service-pipe-probe" && Path.IsPathFullyQualified(args[2]) && Path.IsPathFullyQualified(args[3]))
        {
            return ProbeProductServicePipe(args[2], args[3]);
        }

        var isAcceptanceSmoke = args.Length == 3 && args[1] == "--acceptance-smoke" && Path.IsPathFullyQualified(args[2]);
        if (args.Length != 1 && !isAcceptanceSmoke)
        {
            return 2;
        }
        Application.Run(new MainForm(args[0], isAcceptanceSmoke ? args[2] : null));
#else
        if (args.Length != 1)
        {
            return 2;
        }
        Application.Run(new MainForm(args[0], null));
#endif
        return 0;
    }

#if DEBUG
    private static int ProbeProductServicePipe(string reportPath, string releasePath)
    {
        string result;
        try
        {
            using var pipe = new NamedPipeClientStream(
                ".",
                "BHG.ProductService.v1",
                PipeDirection.InOut,
                PipeOptions.Asynchronous);
            pipe.Connect(5000);
            byte[] request = System.Text.Encoding.ASCII.GetBytes("GET /healthz HTTP/1.1\r\nHost: 127.0.0.1\r\n\r\n");
            try
            {
                pipe.Write(request, 0, request.Length);
                pipe.Flush();
                var response = new byte[256];
                var read = pipe.Read(response, 0, response.Length);
                result = read == 0 ? "connected-no-response" : "unexpected-response";
            }
            catch (IOException)
            {
                result = "connected-no-response";
            }
        }
        catch (UnauthorizedAccessException)
        {
            result = "access-denied";
        }
        catch (IOException exception) when (exception.HResult == unchecked((int)0x80070005))
        {
            result = "access-denied";
        }

        var reportDirectory = Path.GetDirectoryName(reportPath);
        if (!string.IsNullOrEmpty(reportDirectory))
        {
            Directory.CreateDirectory(reportDirectory);
        }
        File.WriteAllText(reportPath, result, new System.Text.UTF8Encoding(false));
        var releaseDeadline = DateTime.UtcNow.AddSeconds(30);
        while (!File.Exists(releasePath) && DateTime.UtcNow < releaseDeadline)
        {
            System.Threading.Thread.Sleep(25);
        }
        return result is "access-denied" or "connected-no-response" ? 0 : 1;
    }
#endif
}
