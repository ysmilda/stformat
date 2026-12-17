using System.Collections.Generic;
using System.Diagnostics;
using System.Linq;

namespace format
{
    // Measures how long the stages of formatting one document take, for the
    // log: a slow save can be TwinCAT, stformat or the wait for the UI thread.
    internal sealed class Stages
    {
        private readonly Stopwatch _total = Stopwatch.StartNew();
        private readonly List<KeyValuePair<string, long>> _stages = new List<KeyValuePair<string, long>>();
        private long _last;

        // Ends a stage: the time since the previous one ended is counted
        // under name, added to what name has already.
        public void End(string name)
        {
            long now = _total.ElapsedMilliseconds;
            Add(name, now - _last);
            _last = now;
        }

        // Ends two stages, of which the first took the given time.
        public void End(string first, long milliseconds, string second)
        {
            Add(first, milliseconds);
            _last += milliseconds;
            End(second);
        }

        public override string ToString()
        {
            string stages = string.Join(", ", _stages.Select(stage => $"{stage.Key} {stage.Value}"));
            return $"{_total.ElapsedMilliseconds} ms ({stages})";
        }

        private void Add(string name, long milliseconds)
        {
            int index = _stages.FindIndex(stage => stage.Key == name);
            if (index < 0)
            {
                _stages.Add(new KeyValuePair<string, long>(name, milliseconds));
                return;
            }

            _stages[index] = new KeyValuePair<string, long>(name, _stages[index].Value + milliseconds);
        }
    }
}
