# A game server on Toskar

A small server for a game whose characters talk, whose quests are written as you play, and whose game master rolls real dice. It's one file, [server.mjs](server.mjs), for Node.js 18 or newer, with no packages. [docs/games.md](../../docs/games.md) has the reasons behind it.

```bash
node examples/game-backend/server.mjs
```

It listens on `http://127.0.0.1:8080`, for this computer only:

| | Send | Get |
| --- | --- | --- |
| `POST /npc/mara` (or `odd`) | `{"player", "message"}` | the character's line as server-sent events: `{"text"}` as it's written, then `{"done", "cut"}` |
| `POST /quest` | `{"place", "seed"}` | a quest as JSON that fits a schema |
| `POST /turn` | `{"player", "message"}` | what happens, after the dice rolled and items given: `{"text", "did", "items"}` |
| `POST /voice` | `{"npc", "text"}` | the line read aloud, as WAV |

```bash
curl -N http://127.0.0.1:8080/npc/mara -d '{"player": "sam", "message": "Is the bridge open?"}'
curl http://127.0.0.1:8080/quest -d '{"place": "the old mill", "seed": 7}'
curl http://127.0.0.1:8080/turn -d '{"player": "sam", "message": "I jump the gap"}'
```

| Setting | |
| --- | --- |
| `TOSKAR_URL`, `TOSKAR_API_KEY` | Toskar's address and key. On the same computer neither is needed |
| `NPC_MODEL` | who speaks and writes quests: `auto`, `profile:<id>`, or a model's id. A small model answers soonest |
| `ACTION_MODEL` | who decides on actions: `raw:<model id>`, one that calls tools. The first `raw:` model listed when left out. A key needs **Drive models directly** for it |
| `PORT` | 8080 |

Before real players use it, add your own sign-in, so a player can't speak as another, and a limit on how often each may ask. It keeps the game in memory, so a restart forgets it.

## From the game

The game calls this server, never Toskar, so no key is in what players download.

**Godot 4**, a line that types itself out:

```gdscript
extends Label

func say(npc: String, message: String) -> void:
	text = ""
	var http := HTTPClient.new()
	http.connect_to_host("127.0.0.1", 8080)
	while http.get_status() in [HTTPClient.STATUS_CONNECTING, HTTPClient.STATUS_RESOLVING]:
		http.poll()
		await get_tree().process_frame
	if http.get_status() != HTTPClient.STATUS_CONNECTED:
		return
	var body := JSON.stringify({"player": "sam", "message": message})
	http.request(HTTPClient.METHOD_POST, "/npc/" + npc, ["Content-Type: application/json"], body)
	var rest := PackedByteArray()
	while http.get_status() in [HTTPClient.STATUS_REQUESTING, HTTPClient.STATUS_BODY]:
		http.poll()
		if http.get_status() == HTTPClient.STATUS_BODY:
			rest.append_array(http.read_response_body_chunk())
		# Whole lines only: a chunk can end inside a letter.
		var end := rest.find(10)
		while end >= 0:
			var line := rest.slice(0, end).get_string_from_utf8()
			rest = rest.slice(end + 1)
			if line.begins_with("data: "):
				text += JSON.parse_string(line.substr(6)).get("text", "")
			end = rest.find(10)
		await get_tree().process_frame
```

**Unity**, a quest:

```csharp
using System.Collections;
using UnityEngine;
using UnityEngine.Networking;

public class QuestGiver : MonoBehaviour
{
    [System.Serializable] class Ask { public string place; }
    [System.Serializable] public class Quest { public string title, goal, reward; public string[] steps; }

    public IEnumerator Fetch(string place, System.Action<Quest> done)
    {
        var body = JsonUtility.ToJson(new Ask { place = place });
        using var request = UnityWebRequest.Post("http://127.0.0.1:8080/quest", body, "application/json");
        yield return request.SendWebRequest();
        if (request.result == UnityWebRequest.Result.Success)
            done(JsonUtility.FromJson<Quest>(request.downloadHandler.text));
        else
            Debug.LogWarning(request.error);
    }
}
```

Unity refuses plain `http` unless **Allow downloads over HTTP** is on in the Player settings. Use `https` for a server that isn't on the player's own computer.
