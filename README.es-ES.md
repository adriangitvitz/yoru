

# Yoru

<img width="2560" height="2560" alt="yoru_agent" src="https://github.com/user-attachments/assets/6ea81dfa-0259-4917-8f95-f5992704171e" />

Un lenguaje de programación de tipado estático para servicios backend, pipelines ETL y orquestación de agentes LLM. Las herramientas, agentes, servidores MCP, actores supervisados y servicios HTTP son primitivas de primer nivel del lenguaje, no bibliotecas.

## Instalación

Requiere Go 1.22+.

```sh
git clone https://github.com/adriangitvitz/yoru
cd yoru
go build ./cmd/yoru
```

El binario resultante se encuentra en `./yoru`. Agregrégalo a tu PATH o invócalo directamente.

## Hola mundo

Crea `hello.yr`:

```yoru
fn main() {
  println("hello, yoru")
}
```

Ejecútalo:

```sh
./yoru run hello.yr
```

## Comandos de la CLI

| Comando | Qué hace |
|---------|--------------|
| `yoru run <file.yr>` | Lexiona, analiza, verifica tipos y evalúa. Si el archivo declara un `service`, se inicia el servidor HTTP. Si existe `fn main()`, se llama automáticamente. |
| `yoru check <file.yr>` | Solo lecciona, analiza y verifica tipos. No evalúa. |
| `yoru repl` | Bucle interactivo de lectura-evaluación-impresión (REPL). |
| `yoru fmt <file.yr>` | Formatea un archivo fuente. |
| `yoru build --target mcp -o <name> <file.yr>` | Genera un binario independiente de servidor MCP que comunica JSON-RPC 2.0 por stdio. |
| `yoru build --target http -o <name> <file.yr>` | Genera un binario independiente de servicio HTTP. |
| `yoru version` | Imprime la versión. |

## Variables de entorno

| Variable | Propósito |
|----------|---------|
| `OPENROUTER_API_KEY` | El cliente LLM usa OpenRouter (recomendado, multiproveedor). Tiene prioridad. |
| `ANTHROPIC_API_KEY` | El cliente LLM usa Anthropic directamente. Se usa solo cuando `OPENROUTER_API_KEY` no está configurada. |

Si ninguna de las variables está configurada, los agentes aún se inician pero `.chat()` devuelve `Result.Err{kind: "llm_not_configured"}`. El resto del lenguaje no se ve afectado.

## Lo que puedes construir hoy

Backends concurrentes con actores supervisados. Servicios REST HTTP con middleware, autenticación JWT y generación de OpenAPI. Pipelines ETL con particionamiento paralelo. Herramientas cuyo JSON Schema se genera desde anotaciones de tipo de Yoru. Agentes LLM que impulsan un ciclo de razonamiento con acceso a herramientas restringido por capacidades. Servidores MCP que cualquier cliente MCP (Claude Desktop, mcp-cli) puede consumir. Equipos multiagente bajo un supervisor que reinicia los procesos hijos que fallan.

## Construir un servidor MCP independiente

Un bloque `tool` junto con un bloque `mcp` se compilan en un binario al que cualquier cliente MCP (Claude Desktop, mcp-cli, personalizado) se comunica a través de JSON-RPC. El esquema `output { ... }` se convierte en el `outputSchema` de red que los clientes usan para analizar los valores devueltos, por lo que no es necesario escribir JSON Schema a mano.

```yoru
tool FxRate {
  description: "Current FX rate. 3-letter ISO currency codes."
  input  { from: String, to: String }
  output {
    from:  String  @doc("3-letter ISO source currency")
    to:    String  @doc("3-letter ISO target currency")
    rate:  Float   @doc("How many `to` units one `from` unit buys")
    as_of: String  @doc("YYYY-MM-DD")
  }
  effect: [HTTP]
  fn run(self, i: FxRate.Input) -> Object {
    let r = HTTP.get("https://api.frankfurter.dev/v1/latest?base=" + i.from + "&symbols=" + i.to)
    let body = JSON.decode(r.body)
    let rates = JSON.get(body, "rates")
    {
      from:  i.from,
      to:    i.to,
      rate:  float(to_string(JSON.get(rates, i.to))),
      as_of: to_string(JSON.get(body, "date"))
    }
  }
}

mcp ResearchServer {
  name: "yoru-research"
  version: "1.0.0"
  tools: [FxRate]
  transport: .stdio
}
```

Generar el binario:

```sh
./yoru build --target mcp --output research-mcp research_mcp.yr
```

## Multiagente con transferencia estructurada

Dos agentes de diferentes proveedores. El primero emite un objeto tipado a través de su bloque `output { ... }`. El entorno de ejecución valida la respuesta JSON, reintenta en caso de fallo de esquema y lo retiqueta como `TripExtractor.Output` para que el segundo agente reciba campos planos de Yoru, no una cadena a analizar.

```yoru
agent TripExtractor {
  model:  "anthropic/claude-3.5-haiku"
  system: "Extract trip parameters. Respond ONLY with valid JSON."
  output {
    destination: String  @doc("city + country")
    days:        Int     @doc("trip length in days")
    budget_usd:  Int     @doc("total budget in USD")
    vibe:        String  @doc("e.g. 'food + culture', 'adventure'")
  }
}

agent ItineraryWriter {
  model:  "openai/gpt-4o-mini"
  system: "Given a structured trip brief, write a concise day-by-day itinerary."
}

fn main() {
  let extractor = spawn TripExtractor()
  let writer    = spawn ItineraryWriter()

  match extractor.chat("4 days in Lisbon, ~$1500, food + history") {
    Err(e)   => println("extractor failed: " + e.kind)
    Ok(trip) => {
      let brief = "Destination: " + trip.destination +
                  "\nDays: " + to_string(trip.days) +
                  "\nBudget: $" + to_string(trip.budget_usd) +
                  "\nVibe: " + trip.vibe
      match writer.chat(brief) {
        Err(e)        => println("writer failed: " + e.kind)
        Ok(itinerary) => println(itinerary)
      }
    }
  }
}
```

Ejecútalo:

```sh
OPENROUTER_API_KEY=sk-or-... ./yoru run trip.yr
```

## Orquestación multiagente con un crítico

Tres especialistas conectados por la función coordinadora. El historiador tiene una herramienta, el sintetizador compone salidas anteriores sin herramientas propias, y el crítico revisa el resultado. Cada `spawn` es una goroutine independiente, por lo que un agente que falle no puede corromper a los demás.

```yoru
tool WikiSummary {
  description: "Look up a topic on Wikipedia."
  input { title: String }
  output: String
  effect: [HTTP]
  fn run(self, i: WikiSummary.Input) -> String {
    let r = HTTP.get("https://en.wikipedia.org/api/rest_v1/page/summary/" + i.title)
    match r {
      Err(_) => "Wikipedia request failed"
      resp   => to_string(JSON.get(JSON.decode(resp.body), "extract"))
    }
  }
}

agent HistoryAgent {
  model: "anthropic/claude-sonnet-4.5"
  system: "History specialist. Use WikiSummary. Answer in 2 sentences."
  tools: [WikiSummary]
  config { max_turns: 4, budget_tokens: 1024 }
}

agent Synthesizer {
  model: "anthropic/claude-sonnet-4.5"
  system: "Combine specialist reports into a 3-sentence briefing. Invent nothing."
  tools: []
}

agent Critic {
  model: "anthropic/claude-sonnet-4.5"
  system: "Reply 'OK: <reason>' or 'ISSUE: <reason>'. No prose."
  tools: []
}

fn main() {
  let historian = spawn HistoryAgent()
  let synth     = spawn Synthesizer()
  let critic    = spawn Critic()

  let history  = historian.chat("Brief historical context for Berlin.") ?? "n/a"
  let briefing = synth.chat("Compose a traveler briefing:\n" + history) ?? "n/a"
  let verdict  = critic.chat("Review this briefing:\n" + briefing)      ?? "n/a"

  println("BRIEFING:\n" + briefing + "\n\nVERDICT: " + verdict)
}
```
