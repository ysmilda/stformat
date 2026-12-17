using System;
using System.Collections.Concurrent;
using System.Diagnostics;
using System.IO;
using System.Threading;
using Microsoft.VisualStudio.Threading;

namespace format
{
    // Keeps one "stformat --serve" process running and formats through it.
    // Starting a process takes a few hundred milliseconds on a machine with a
    // virus scanner, a request to a running one about a millisecond. That is
    // short enough to wait for on the UI thread, so a document can be read,
    // formatted and written back without giving the UI thread away: after a
    // save TwinCAT can keep it busy for seconds.
    //
    // The server is an optimisation only. Whenever it cannot answer, TryFormat
    // returns false and the caller starts stformat for the one request.
    internal static class FormatServer
    {
        // How long a caller, usually the UI thread, waits for an answer.
        private const int TimeoutMilliseconds = 500;

        // A server that keeps failing is not started again in this session.
        private const int MaxFailures = 3;

        private static readonly object Sync = new object();
        private static Session _session;
        private static int _failures;

        // Starts the server in the background unless it runs already, so it
        // is ready by the time something is formatted. Never blocks.
        internal static void Start(string executable)
        {
            if (executable is null)
            {
                return;
            }

            lock (Sync)
            {
                if (_session is null && _failures < MaxFailures)
                {
                    _session = new Session(executable);
                }
            }
        }

        // Formats input, UTF-8 encoded ST. Returns false when the server did
        // not answer; otherwise either output or error is set. Safe to call
        // from any thread.
        internal static bool TryFormat(string executable, byte[] input, out byte[] output, out string error)
        {
            output = null;
            error = null;

            Start(executable);
            Session session;
            lock (Sync)
            {
                session = _session;
            }

            if (session is null)
            {
                return false;
            }

            if (session.TryFormat(input, out output, out error))
            {
                return true;
            }

            // Replaces a server that just stopped, so the next request does
            // not have to wait for a new one; does nothing while it starts.
            Start(executable);
            return false;
        }

        private static void Failed(Session session, string reason)
        {
            lock (Sync)
            {
                if (_session != session)
                {
                    return;
                }

                _session = null;
                _failures++;
            }

            Log.Warning($"stformat server stopped: {reason}");
        }

        private sealed class Request
        {
            public byte[] Input;
            public byte[] Output;
            public string Error;

            // Set once the request is answered or the session has ended. Not
            // disposed: the worker may still set it after a caller gave up.
            public readonly ManualResetEventSlim Done = new ManualResetEventSlim();
        }

        // One server process. A thread of its own talks to it, so a server
        // that hangs blocks neither a caller nor a thread pool thread.
        private sealed class Session
        {
            private readonly string _executable;
            private readonly BlockingCollection<Request> _requests = new BlockingCollection<Request>();
            private volatile System.Diagnostics.Process _process;
            private volatile bool _ready;

            public Session(string executable)
            {
                _executable = executable;
                new Thread(Run) { IsBackground = true, Name = "stformat server" }.Start();
            }

            public bool TryFormat(byte[] input, out byte[] output, out string error)
            {
                output = null;
                error = null;
                if (!_ready)
                {
                    return false;
                }

                var request = new Request { Input = input };
                try
                {
                    _requests.Add(request);
                }
                catch (InvalidOperationException)
                {
                    // The session ended in the meantime.
                    return false;
                }

                // A plain wait on the UI thread lets COM calls in, which could
                // change the document that is being formatted.
                bool answered;
                using (NoMessagePumpSyncContext.Default.Apply())
                {
                    answered = request.Done.Wait(TimeoutMilliseconds);
                }

                if (!answered)
                {
                    Failed(this, $"no answer within {TimeoutMilliseconds} ms");
                    Kill();
                    return false;
                }

                output = request.Output;
                error = request.Error;
                return output is not null || error is not null;
            }

            private void Run()
            {
                string reason;
                try
                {
                    var watch = Stopwatch.StartNew();
                    var startInfo = new ProcessStartInfo
                    {
                        FileName = _executable,
                        Arguments = "--serve",
                        UseShellExecute = false,
                        CreateNoWindow = true,
                        RedirectStandardInput = true,
                        RedirectStandardOutput = true,
                    };

                    // The server ends when its input does, which is also what
                    // happens when Visual Studio exits or crashes.
                    using (var process = new System.Diagnostics.Process { StartInfo = startInfo })
                    {
                        process.Start();
                        _process = process;
                        using (Stream stdin = process.StandardInput.BaseStream)
                        using (Stream stdout = process.StandardOutput.BaseStream)
                        {
                            // An empty request gets an empty answer. An older
                            // stformat exits on the unknown flag instead.
                            Exchange(stdin, stdout, new Request { Input = new byte[0] });
                            _ready = true;
                            Log.Info($"stformat server ready in {watch.ElapsedMilliseconds} ms");

                            foreach (Request request in _requests.GetConsumingEnumerable())
                            {
                                try
                                {
                                    Exchange(stdin, stdout, request);
                                }
                                finally
                                {
                                    request.Done.Set();
                                }
                            }
                        }
                    }

                    reason = "session ended";
                }
                catch (Exception ex)
                {
                    reason = ex.Message;
                }

                _ready = false;
                Failed(this, reason);

                // Nobody answers the requests that are left; let their callers
                // go on without the server.
                _requests.CompleteAdding();
                while (_requests.TryTake(out Request left))
                {
                    left.Done.Set();
                }

                Kill();
            }

            // Sends one request and reads its answer. See serve.go for the
            // format of both.
            private static void Exchange(Stream stdin, Stream stdout, Request request)
            {
                byte[] input = request.Input;
                var message = new byte[4 + input.Length];
                message[0] = (byte)input.Length;
                message[1] = (byte)(input.Length >> 8);
                message[2] = (byte)(input.Length >> 16);
                message[3] = (byte)(input.Length >> 24);
                Buffer.BlockCopy(input, 0, message, 4, input.Length);
                stdin.Write(message, 0, message.Length);
                stdin.Flush();

                byte[] head = Read(stdout, 5);
                int length = head[1] | head[2] << 8 | head[3] << 16 | head[4] << 24;
                if (head[0] > 1 || length < 0)
                {
                    throw new InvalidDataException("unexpected answer");
                }

                byte[] payload = Read(stdout, length);
                if (head[0] == 0)
                {
                    request.Output = payload;
                }
                else
                {
                    request.Error = System.Text.Encoding.UTF8.GetString(payload);
                }
            }

            private static byte[] Read(Stream stream, int length)
            {
                var bytes = new byte[length];
                int done = 0;
                while (done < length)
                {
                    int read = stream.Read(bytes, done, length - done);
                    if (read == 0)
                    {
                        throw new EndOfStreamException("stformat exited");
                    }

                    done += read;
                }

                return bytes;
            }

            // Ends the process, which also ends a read the worker is stuck in.
            private void Kill()
            {
                try
                {
                    _process?.Kill();
                }
                catch (Exception)
                {
                    // Exited already.
                }
            }
        }
    }
}
