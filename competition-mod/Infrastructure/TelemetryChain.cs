using System.Security.Cryptography;
using System.Text.Json;
using SpireRace.Models;

namespace SpireRace.Infrastructure;

public sealed class TelemetryChain
{
    private readonly RaceSettings _settings;
    private ulong _sequence;
    private string _previousHash = "";

    public TelemetryChain(RaceSettings settings) => _settings = settings;

    public void Reset()
    {
        _sequence = 0;
        _previousHash = "";
    }

    public TelemetryEventDto Create(string matchId, string teamId, string eventType, Dictionary<string, object?> payload)
    {
        ulong sequence = ++_sequence;
        long clientUnixMs = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds();
        byte[] canonical = Canonical(matchId, teamId, sequence, clientUnixMs, eventType, payload, _previousHash);
        byte[] hash = SHA256.HashData(canonical);
        using ECDsa key = SettingsStore.LoadDeviceKey(_settings);
        string signature = Convert.ToBase64String(key.SignHash(hash, DSASignatureFormat.Rfc3279DerSequence));
        TelemetryEventDto result = new()
        {
            MatchId = matchId, TeamId = teamId, Sequence = sequence, ClientUnixMs = clientUnixMs,
            EventType = eventType, Payload = payload, PreviousHash = _previousHash,
            Hash = Convert.ToHexString(hash).ToLowerInvariant(), Signature = signature
        };
        _previousHash = result.Hash;
        return result;
    }

    private static byte[] Canonical(string matchId, string teamId, ulong sequence, long clientUnixMs, string eventType, Dictionary<string, object?> payload, string previousHash)
    {
        using MemoryStream stream = new();
        using (Utf8JsonWriter writer = new(stream))
        {
            writer.WriteStartObject();
            writer.WriteString("match_id", matchId);
            writer.WriteString("team_id", teamId);
            writer.WriteNumber("sequence", sequence);
            writer.WriteNumber("client_unix_ms", clientUnixMs);
            writer.WriteString("event_type", eventType);
            writer.WritePropertyName("payload");
            JsonSerializer.Serialize(writer, new SortedDictionary<string, object?>(payload, StringComparer.Ordinal));
            writer.WriteString("previous_hash", previousHash);
            writer.WriteEndObject();
        }
        return stream.ToArray();
    }
}
