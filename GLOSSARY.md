# MeteoSwiss MCP

An MCP server that answers weather questions about places in Switzerland from MeteoSwiss open data.

## Language

### Places

**Forecast point**:
A place for which MeteoSwiss publishes a local forecast, identified by its **Point type** together with its point id.
_Avoid_: City, location, station (when any point type is meant)

**Point type**:
The kind of **Forecast point**: a weather station, a postal code centre, or a **Point of interest**.
_Avoid_: Category, kind

**Point of interest**:
A **Forecast point** that is neither a station nor a postal code centre: mostly peaks, passes and mountain huts, plus a few broad areas such as "Ouest romand".
_Avoid_: Mountain point, POI

### Forecasts

**Forecast run**:
One hourly publication of local forecasts for all **Forecast points**, identified by its reference time.
_Avoid_: Update, version, file

**Daily summary**:
The forecast for one **Forecast point** on one local calendar day, reduced to a few headline values.
_Avoid_: Daily forecast, day report

### Snow and freezing

**Freezing level**:
The altitude, in metres above sea level, of the 0 °C isotherm above a **Forecast point**.
_Avoid_: Zero-degree line, snow line, snowfall limit

**Snowfall limit**:
The altitude below which falling snow turns to rain; usually a few hundred metres below the **Freezing level**, and not the same thing.
_Avoid_: Snow line, snow level
