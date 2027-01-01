package betrug

// nebendomains gehören Marken, ähneln ihnen aber so, dass sie sonst auffielen.
// Aufgefallen beim Abgleich mit der Tranco-Rangliste, Betreiber am 31.12.2026
// geprüft: Z laut Zertifikat, W leitet auf die Hauptseite der Marke, T laut
// Seitentitel.
const nebendomains = "ingbank.pl ingbank.com.tr " + // Z ING Bank Śląski, ING Bank A.Ş.
	"telekom-mail.gr " + // Z Hellenic Telecommunications Organization
	"dhlparcel.co.uk dhlparcel.pl dhlparcel.nl " + // Z Deutsche Post AG, .nl W auf dhlecommerce.nl
	"santanderbank.com " + // Z Santander Bank N.A.
	"vodafonemail.de amazonwebservices.com gls-parcelshop.eu " + // W mail.vodafone.de, aws.amazon.com, gls-group.com
	"zalando-outlet.de aldi-onlineshop.de " + // T
	"google.tk google.ml google.ga google.cf google.cc gogle.work" // W oder T Google
